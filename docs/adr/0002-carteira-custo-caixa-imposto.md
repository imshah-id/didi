# ADR-0002 — Carteira: custo médio, caixa implícito, imposto fora, visibilidade ao assistente

**Status:** aceita (08/11/2026), após quatro rodadas de revisão; decorrências (a), (c) e (e) aplicadas no mesmo dia (F11.1), (b) e (d) também em 08/11/2026 (F11.2), (f) em 09/11/2026 (F11.3: tabela reconferida contra a base e implementada em `internal/portfolio/classes.go`)  
**Decisores:** Paulo Bortolotti  
**Contexto técnico:** Didi v0.9.0 — base de cotações, eventos corporativos
confirmados com série ajustada, indicadores, sinais descritivos, benchmark
(CDI, ETFs) e retorno real (IPCA), por CLI, MCP, HTTP e `pkg/didi`.
PRD da fase: [PRD-F11-CARTEIRA.md](../PRD-F11-CARTEIRA.md).

## Contexto

A Fase 11 introduz a primeira entidade do Didi que não vem de uma fonte
pública: **movimentações registradas pela própria pessoa**. Tudo o que a
carteira mostra — posição, preço médio, caixa, rentabilidade — é derivado
delas e dos preços e eventos da base. Quatro escolhas moldam esses números
de um jeito que, revertido depois, invalida o que já foi mostrado e
guardado em planilhas, conversas com o assistente ou telas da plataforma.
Por isso ficam registradas aqui, antes da primeira linha de código da
F11.1.

Fatos que pesam:

1. **Fiscal.** Para pessoa física no Brasil, o custo de aquisição de ações é
   o **preço médio ponderado por CPF**, somando todas as corretoras,
   incluindo custos de corretagem e emolumentos, reduzido nas vendas pelo
   PM vigente; não há escolha de lotes (FIFO/LIFO). Regras de alíquota,
   isenção por volume vendido (só para ações), compensação de prejuízo e
   tributação de proventos **mudam**: o IRRF sobre JCP foi 15 % até 2025,
   a MP 1.303/2025 chegou a propor 20 % e a LC 224/2025 fixou **17,5 % a
   partir de 01/01/2026** — três movimentos em dois anos; a Lei 15.270/2025
   criou retenção sobre dividendos quando **uma mesma companhia** paga a
   uma mesma pessoa física acima de R$ 50 mil no mês, além do IRPFM anual
   sobre a renda total, com base de cálculo ainda controversa e
   judicialização em curso. O que escapa ao Didi: posições da mesma
   companhia fora da base, a renda total da pessoa e o desfecho dessas
   controvérsias.
2. **Operacional.** A custódia da B3 é em quantidades inteiras; eventos
   sobre ações geram frações que a companhia vende em leilão e credita em
   dinheiro depois. A nota de corretagem traz custos; o extrato de
   negociação da Área do Investidor não traz.
3. **Metodológico.** Rentabilidade de carteira depende de como se trata o
   dinheiro que entra e sai. Sem noção de caixa, proventos "somem" (viram
   saída) e toda compra parece aporte: o TWR mede só variação de preço e o
   MWR fica sem sentido. Com caixa obrigatório, a pessoa precisa escriturar
   cada aporte antes de registrar a primeira compra.
4. **Produto.** O valor do Didi é não inventar: ausência ≠ zero, estimado ≠
   registrado. Qualquer número que dependa de informação que a base não tem
   (dividendos da mesma companhia recebidos por posições fora da base,
   prejuízos acumulados de anos anteriores, custos não informados) não pode
   ser apresentado como fato.
5. **Privacidade.** Até aqui a base continha só dados públicos. A carteira
   é dado pessoal, no mesmo arquivo SQLite que o servidor MCP e a API HTTP
   leem; o assistente passa a poder ver o patrimônio da pessoa.
6. **ADR-0001.** Fatos e derivações declaradas, sim; juízo, não. "Quanto
   devo de imposto" é cálculo, não juízo — mas um cálculo cujos insumos o
   Didi não controla.

## Decisões

Quatro decisões, cada uma com alternativas consideradas.

### D1 — Custo: preço médio da Receita, custos só se informados

| | Alternativa | Prós | Contras |
| --- | --- | --- | --- |
| A | **Preço médio ponderado** por carteira × ISIN, incluindo custos informados; vendas baixam pelo PM | É a regra fiscal; um número por posição; fácil de conferir com a corretora | Não permite "qual lote vendi" — e não precisa, no Brasil |
| B | Lotes (FIFO/LIFO/específico) | Comum em software estrangeiro; mostra ganho por lote | Não é a regra brasileira; multiplica estados e perguntas sem comprador |
| C | PM **estimando custos** quando não informados (corretagem típica + emolumentos por tabela) | Aproxima o extrato da B3 da nota de corretagem | Inventa; a tabela muda e varia por corretora; erro silencioso no PM |

**Decisão: A.** Custos entram só pela coluna `fees` da movimentação; sem
ela, PM sem custos e a resposta declara `fees_informed: false` por posição.

**Premissa declarada:** o PM é calculado por **carteira × ISIN**. Ele só
coincide com o PM fiscal quando **uma carteira equivale a um CPF e contém
todas as posições dele**, em todas as corretoras. Duas carteiras do mesmo
CPF com o mesmo ISIN, ou posições fora do Didi, fazem o PM divergir do
fiscal; a documentação diz isso e a resposta não afirma "PM fiscal", só
"PM da carteira".

Bonificação soma ao custo o valor unitário atribuído quando o evento o
traz; sem ele, soma zero com aviso. **O caso sem valor será o comum**: as
bonificações da F6 vêm do detector ou de cadastro manual, e o `detail_json`
dos eventos da CVM guarda período-base, exercício e forma de pagamento, não
o custo atribuído. O efeito de somar zero é PM menor e, portanto, ganho
realizado maior — erro **conservador**, corrigível por movimentação manual
de ajuste de custo. Frações geradas por eventos ficam pendentes (quantidade
não inteira exposta como tal) até uma `venda_fracao` da pessoa.

### D2 — Caixa: implícito, a zero por cento

| | Alternativa | Prós | Contras |
| --- | --- | --- | --- |
| A | **Sem caixa**: compras e vendas são fluxos externos; proventos são saída | Simples; "rentabilidade dos ativos" | Proventos não contam como retorno da carteira — errado para quem investe em renda; MWR perde o sentido |
| B | **Caixa obrigatório**: toda compra precisa de saldo vindo de `aporte` registrado | Retrato fiel da conta na corretora | Barreira de entrada; quem só tem o extrato de negociação não consegue usar |
| C | **Caixa implícito**: saldo começa em zero e não rende; vendas e proventos creditam, compras debitam; compra sem saldo gera **aporte implícito** do valor faltante, na mesma data, declarado como tal; `aporte`/`retirada` explícitos existem para quem quer o retrato fiel | Quem registra só negócios obtém TWR e MWR corretos para "o dinheiro que entrou e saiu"; quem registra tudo obtém B; os dois casos são declarados na resposta | O caixa parado a 0 % subestima quem deixa dinheiro em conta remunerada; o conceito de "aporte implícito" precisa ser explicado |

**Decisão: C.** Toda resposta de rentabilidade lista `flows` com
`implicit: true|false` por fluxo e `notes` com "caixa a 0 %". Uma opção
`--cash-mode none` pode oferecer A para quem quer só variação de preço;
B é o próprio C com aportes registrados. Proventos entram no caixa como
**estimativa** pelos eventos confirmados × posição na data-com, na **data
de pagamento** (ou na data ex, declarado, quando o evento não tem data de
pagamento); `provento_recebido` registrado pela pessoa sobrepõe a
estimativa e a resposta mostra `estimated` e `recorded` separados.

Valor creditado: o caixa deve refletir o que cai na conta, então

- **JCP** entra **líquido do IRRF**, pela alíquota **vigente na data de
  pagamento**, lida de uma **tabela datada** no código (15 % até
  31/12/2025; 17,5 % desde 01/01/2026, LC 224/2025) e declarada em `notes`
  com a vigência usada. A alternativa "JCP bruto como os demais" foi
  rejeitada: superestimaria sistematicamente o caixa em carteiras com
  ITSA4, BBAS3 e afins, sem ganho de honestidade — a retenção é mecânica e
  certa.
- **Dividendos e rendimentos** entram **brutos**. A retenção da Lei
  15.270/2025 depende de a mesma companhia ter pago mais de R$ 50 mil à
  pessoa no mês somando posições que podem estar fora da base, de uma base
  de cálculo ainda controversa e de controvérsia judicial; aplicá-la seria
  palpite. `notes` avisa que o valor é bruto.

Convenção de fluxo: fluxos externos ocorrem no **início do dia**; o retorno
do dia é `V_t / (V_{t−1} + F_t) − 1`. No primeiro dia da carteira
`V_{t−1} = 0` e o denominador é o aporte (implícito ou não), o que mantém a
fórmula definida.

### D3 — Imposto: fora do cálculo; insumos, sim

| | Alternativa | Prós | Contras |
| --- | --- | --- | --- |
| A | **Calcular IR** (ganho por mês, isenção, alíquota por classe, DARF, compensação) | Responde à pergunta seguinte da pessoa | Depende do que a base não tem (vendas e prejuízos fora do Didi, dividendos de outras fontes, regras do ano); muda de lei em lei; um erro gera multa real; é o tipo de número que passa a ser citado como fato |
| B | **Insumos declarados**: vendas por mês e por classe (ações, FIIs, ETFs, BDRs), resultado realizado pelo PM, proventos por tipo, PM por posição — com `notes` dizendo que não é apuração de imposto | Tudo o que o Didi sabe com certeza; serve de entrada para quem calcula (pessoa, contador, outro programa) | Não responde "quanto devo"; a plataforma terá de calcular fora |
| C | Nada sobre vendas | Zero risco | Joga fora um relatório que a base calcula com segurança |

**Decisão: B.** O Didi não **apura** imposto em nenhuma porta. Aplicar a
retenção na fonte do JCP por tabela datada (D2) **não é apuração**: é
reproduzir mecanicamente o que a fonte pagadora já fez, para que o caixa
seja o da conta; apuração é somar ganhos, aplicar isenções, compensar
prejuízos e calcular o que falta pagar — isso fica fora. Se a pergunta
vier, a apuração vive fora do módulo (como as recomendações na ADR-0001),
consumindo `pkg/didi` ou a API HTTP, e assume sozinha as regras do ano.

**Classes de ativo.** O relatório de vendas por classe exige classificar o
ISIN, e classe errada induz erro fiscal (a isenção por volume vendido só
vale para ações). A regra é **declarada e fechada**, e parte da
**especificação** (`especi`), não do BDI: na base real o mesmo tipo aparece
sob vários BDIs (ON em 02, 07, 08, 10 e 58; DRN em 02 e 34; CI em 05, 12,
13, 14 e 58), e a posição é por ISIN, então a classe tem de ser estável
entre lote-padrão, fracionário e os demais. O **primeiro token** da
especificação normalizada (sem espaços à direita, antes de `*`) dá o tipo;
o BDI 10 força `direito` ou `recibo` (recibos de subscrição vêm com token
`ON`/`PN` e não são ações para PM nem isenção); e `CI` é desdobrada pelo
**histórico de BDIs do ISIN**, não pelo BDI da linha, porque **a B3
reclassificou Fiagros e FIIs para o BDI 14 a partir de 28/10/2025**
(45 ISINs de cotas em mais de um BDI na base de 08/11/2026): esteve no 12
→ `fii`; senão no 13 → `fiagro`; senão no 14 antes de 28/10/2025 →
`etf`; senão no 14 só depois dessa data → **`cota`** (tipo não
determinável pela base, pois o BDI 14 passou a receber ETFs, Fiagros e
FIIs novos lado a lado — 61 ISINs em 08/11/2026 — com classe fixável pela
pessoa); senão `desconhecida`. Resta um ambíguo (VHFA11). A classe `etf`
carrega o aviso de que ETFs de renda fixa têm tributação própria e não se
distinguem na base. A tabela fica em código
e no PRD-F11 §10.1, com **reconferência obrigatória na F11.3**; o que não
casar é **`desconhecida`**, nunca palpite.

### D4 — Visibilidade: carteira exposta ao assistente por default, com desligamento

| | Alternativa | Prós | Contras |
| --- | --- | --- | --- |
| A | Tools de carteira **ligadas** no MCP, com `didi mcp --no-portfolio` para esconder | Uso pessoal: o assistente é da própria pessoa; "minha carteira rendeu quanto?" funciona de saída | Um MCP compartilhado (equipe, servidor) expõe patrimônio sem querer |
| B | Desligadas por default, `--portfolio` para ligar | Conservador | A feature principal da fase não funciona até a pessoa descobrir a flag |
| C | Base separada para a carteira | Isolamento físico | Quebra o invariante "uma base, uma revisão, um backup"; a carteira precisa dos preços e eventos da mesma base |

**Decisão: A**, com quatro salvaguardas: a API HTTP continua só em loopback
(e `--allow-remote` passa a avisar que expõe a carteira); nenhuma porta
além da CLI e de `pkg/didi` escreve movimentações; `get_coverage` informa
que a carteira existe (contagens e datas) sem valores — e **com
`--no-portfolio` esse bloco também some**, senão o MCP revelaria que há
carteira; e a documentação de backup passa a dizer que a cópia contém dado
pessoal (a carteira vai no `VACUUM INTO` como as demais tabelas, por
decisão: uma base, uma revisão, um backup).

## Consequências

- Positivas: números de carteira conferíveis com a corretora e, quando a
  carteira é o CPF inteiro, com a declaração de IR (D1); rentabilidade
  honesta para o uso mínimo e fiel
  para o uso completo, sempre declarando qual foi (D2); a fronteira "o
  Didi não inventa" sobrevive à fase mais sensível (D3); a feature funciona
  de saída e a pessoa tem um botão para esconder (D4). Tudo é derivado das
  movimentações, então mudar uma regra de cálculo no futuro não exige
  migração de dados — só recálculo.
- Negativas: a pergunta "quanto devo de DARF?" não tem resposta no Didi;
  "aporte implícito" é um conceito a explicar na documentação e nas tools;
  PM sem custos quando a pessoa importa só o extrato da B3 (declarado, mas
  ainda assim menor que o real); PM por carteira diverge do fiscal quando a
  carteira não é o CPF inteiro; caixa a 0 % subestima quem tem conta
  remunerada; a tabela de IRRF do JCP precisa de manutenção a cada mudança
  de lei (pequena, datada, testada); backups passam a conter dado pessoal.
- Trabalho decorrente (se aceita): (a) F11.1 pode começar com o schema v4
  (a base está em v3) e o cálculo de posição; (b) descrições das tools de
  carteira com aviso próprio (valores derivados de registros da pessoa;
  estimativas e implícitos declarados) além do `AdviceCaveat`; (c) README e
  PRD §9 ganham "fora do escopo: apuração de imposto" apontando para esta
  ADR; (d) aviso em `didi serve --allow-remote`; (e) `docs/BACKUP.md` passa
  a avisar que a cópia contém a carteira; (f) tabela de classes por
  `codbdi`/`especi` fixada no PRD-F11 antes da F11.3.

## Quando revisitar

- Se a Receita mudar a regra de custo (lotes) — improvável — D1 muda; como
  nada derivado é persistido, é recálculo.
- Se a pessoa pedir "quanto devo" com frequência, a resposta é um módulo de
  apuração **fora** do Didi, consumindo os insumos de D3; não mover o cálculo
  para dentro.
- Se o Didi passar a servir mais de uma pessoa (hospedado, multiusuário —
  hoje fora do escopo), D4 inverte para desligado por default e a carteira
  passa a exigir identidade.
- Se surgir fonte aberta de custos por negócio (nota de corretagem
  estruturada), `fees` pode ser preenchido por importação — sem estimar.

## Referências

- [PRD-F11-CARTEIRA.md](../PRD-F11-CARTEIRA.md) §3 (modelo), §4 (defaults),
  §10 (riscos), §11 (origem desta ADR).
- [ADR-0001](0001-recomendacoes.md): fatos e derivações declaradas, juízo
  fora do módulo.
- PRD §6 (nada inferido em silêncio) e §9 (fora do escopo).
- Instrução Normativa RFB 1.585/2015, art. 59 (custo médio ponderado de
  ações para pessoa física) — conferir a redação vigente na implementação.
- Lei Complementar 224/2025 (IRRF sobre JCP a 17,5 % a partir de 2026);
  Lei 15.270/2025 (retenção sobre dividendos acima de R$ 50 mil/mês por
  companhia e IRPFM) — conferir vigência e regulamentação na implementação.
