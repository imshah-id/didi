# Didi — Fase 11: carteira

**Status:** rascunho para revisão · **Data:** 08/11/2026  
**Entrega desta etapa:** definição do produto, sem implementação.  
**Base:** [CASOS-DE-USO.md](CASOS-DE-USO.md) UC-13, [PRD-F6](PRD-F6-EVENTOS.md)
(eventos confirmados), [PRD-F7](PRD-F7-INTEGRACAO.md) (indicadores e portas),
[PRD-F9](PRD-F9-BENCHMARK.md) (benchmark e IPCA),
[ADR-0001](adr/0001-recomendacoes.md) (o Didi não recomenda).

## 1. Problema

Tudo o que o Didi responde hoje é sobre **um ativo**: PETR4 rendeu tanto,
pagou tanto, bateu o CDI. A pergunta que a pessoa realmente faz é "**a minha
carteira** rendeu quanto?", e ela não tem resposta sem três coisas que a base
não tem: o que foi comprado e vendido, quando e a que preço; a posição que
isso gera em cada data; e um método de rentabilidade que trate aportes e
retiradas de forma honesta.

É também a fase que mais depende de decisões de produto, porque toca custódia
(o que é uma carteira, de quem, em quantas corretoras), custo (como o custo
de aquisição é apurado) e imposto (o que o Didi calcula e o que deixa para a
pessoa). Este PRD propõe defaults para cada uma e marca as que merecem ADR.

## 2. Objetivo e solução proposta

Adicionar ao Didi um **livro de movimentações com proveniência própria** e,
sobre ele, **posições, custo e rentabilidade calculados sob demanda** a partir
dos preços e dos eventos confirmados que a base já tem. Três pilares, com a
mesma disciplina das fases anteriores:

1. **Movimentações são fatos registrados pela pessoa** (CLI ou CSV), nunca
   deduzidos: compra, venda, subscrição, transferência de custódia, aporte e
   retirada de caixa, provento recebido (opcional), venda de frações.
   Cada uma tem origem, arquivo e linha, trilha de auditoria; corrigir é
   cancelar e recriar, com motivo.
2. **Posição, custo médio e caixa são derivações**, recalculadas a cada
   consulta a partir das movimentações e dos eventos sobre ações
   (desdobramento, grupamento, bonificação) **confirmados** na base. Nada é
   persistido além das movimentações.
3. **Rentabilidade usa só o que a base sabe**: valor da carteira dia a dia
   pelos fechamentos do COTAHIST, proventos em dinheiro pelos eventos
   confirmados × posição na data-com, retorno ponderado pelo tempo (TWR) e
   pelo dinheiro (MWR/XIRR), comparação com CDI/BOVA11 (F9) e deflação pelo
   IPCA (F9.1) reaproveitando o que existe.

O que **não** muda: a série bruta, os eventos e as séries de referência
continuam exatamente como estão; a carteira só lê deles.

## 3. Modelo

### 3.1 Entidades

| Entidade | O que é | Persistida? |
| --- | --- | --- |
| **Carteira** (`portfolios`) | Nome, descrição, moeda (`R$`), criada em. Uma base pode ter várias ("principal", "filhos", "teste") | Sim |
| **Movimentação** (`movements`) | Fato datado sobre uma carteira: tipo, data do negócio, instrumento (ISIN + ticker negociado), quantidade, preço unitário, custos, valor, conta/corretora (texto livre, opcional), nota, origem (`manual`, `csv`, `b3_extrato`), import_id + linha, status (`ativo` / `cancelado`), motivo, revisão | Sim |
| **Auditoria** (`movement_changes`) | Toda criação e cancelamento, com antes/depois e motivo | Sim |
| **Posição** | Por carteira × ISIN em uma data: quantidade, custo total, preço médio, frações pendentes | Não — derivada |
| **Caixa** | Saldo em R$ da carteira em uma data (ver 3.4) | Não — derivada |
| **Valorização** | Posição × fechamento da data (ou último fechamento anterior, declarado) + caixa | Não — derivada |
| **Fluxo externo** | Aportes e retiradas (explícitos ou implícitos, ver 3.4): o que separa TWR de MWR | Não — derivada |

Identidade do instrumento: a movimentação guarda o **ticker como negociado**
e o **ISIN resolvido na data do negócio** a partir de `observations`. A
posição agrupa por **ISIN**, então `PETR4F` (fracionário) soma em `PETR4`, e
uma troca de ticker (UC-16) não parte a posição. Ticker sem cotação na data
(ou ambíguo) exige `--isin`; nunca se adivinha.

### 3.2 Tipos de movimentação

| Tipo | Efeito na quantidade | Efeito no custo | Efeito no caixa |
| --- | --- | --- | --- |
| `compra` | +q | +(q × preço + custos) | −(q × preço + custos) |
| `venda` | −q (erro se > posição) | −(q × PM); resultado realizado = q × preço − custos − q × PM | +(q × preço − custos) |
| `subscricao` | +q | +(q × preço de emissão + custos) | −idem |
| `transferencia_entrada` | +q | +custo informado (obrigatório) | 0 |
| `transferencia_saida` | −q | −(q × PM) | 0 |
| `venda_fracao` | zera a fração pendente do evento referido | −(fração × PM) | +valor creditado |
| `provento_recebido` | 0 | 0 | +valor líquido (sobrepõe a estimativa do evento, ver 3.5) |
| `aporte` / `retirada` | 0 | 0 | ±valor; **fluxo externo** |

Não existem: posição vendida, day-trade, aluguel, derivativos, moeda
estrangeira. Venda acima da posição é erro, não posição negativa.

### 3.3 Eventos sobre ações (automáticos)

Um evento **confirmado** de `desdobramento`, `grupamento` ou `bonificacao`
para o ISIN, com data ex dentro do período em que há posição, é aplicado na
data ex, usando o mesmo fator da série ajustada:

- quantidade nova = ⌊quantidade × num / den⌋; a parte fracionária fica como
  **fração pendente** (a companhia vende as frações em leilão e credita o
  dinheiro depois; a pessoa registra `venda_fracao` quando souber o valor);
- desdobramento e grupamento não alteram o custo total (o PM muda pela
  quantidade);
- bonificação aumenta o custo total pelo **valor unitário atribuído** quando
  o evento o traz (`detail_json`), e por zero com aviso quando não traz — é a
  regra da Receita para custo de ações bonificadas, e a pessoa pode corrigir
  por uma movimentação manual. O caso **sem valor será o comum** (as
  bonificações da F6 vêm do detector ou de cadastro manual); somar zero dá
  PM menor e ganho realizado maior, erro conservador.

Eventos `proposto`, `rejeitado` ou `cancelado` nunca entram. A resposta
declara `events_applied` (ids), como a série ajustada declara
`events_used`.

### 3.4 Caixa e fluxos externos

Sem caixa, a rentabilidade mente: ou os proventos "somem" da carteira, ou
toda compra parece aporte. Mas exigir que a pessoa escriture cada aporte
afasta o uso casual. Proposta: **caixa implícito**.

- A carteira tem um saldo de caixa, começando em zero, que não rende nada
  (declarado nas notas).
- Vendas e proventos creditam o caixa; compras debitam.
- Se uma compra deixaria o caixa negativo, o Didi registra um **aporte
  implícito** do valor que faltou, na mesma data. Ele aparece em
  `flows` com `implicit: true`, nunca é persistido.
- `aporte` e `retirada` explícitos existem para quem quer o retrato fiel
  (dinheiro parado na corretora, saque de proventos). Com eles, o implícito
  só acontece quando ainda assim faltar dinheiro.

Resultado: quem só registra compras e vendas obtém TWR e MWR corretos para
"o dinheiro que entrou e o que saiu"; quem registra tudo obtém o retrato da
conta na corretora. Em ambos os casos a resposta diz qual foi.

### 3.5 Proventos

Para cada evento em dinheiro **confirmado** do ISIN com data-com em que a
carteira tinha posição: valor estimado = quantidade na data-com × valor
bruto por unidade. Crédito no caixa na **data de pagamento** (ou na data
ex, declarado, quando o evento não tem data de pagamento).

- `dividendo` e `rendimento`: **bruto, declarado**. A retenção da Lei
  15.270/2025 só ocorre quando a mesma companhia paga mais de R$ 50 mil à
  pessoa no mês, somando posições que podem estar fora da base, com base
  de cálculo ainda controversa; aplicá-la seria palpite.
- `jcp`: **líquido do IRRF pela alíquota vigente na data de pagamento**,
  de uma tabela datada no código (15 % até 31/12/2025; 17,5 % desde
  01/01/2026, LC 224/2025), declarada em `notes`. Retenção mecânica, não
  apuração de imposto (ADR-0002 D3).
- `provento_dinheiro` (tipo genérico da CVM): bruto, com aviso.

Uma movimentação `provento_recebido` com o mesmo ISIN e data de pagamento
**substitui** a estimativa (o valor que caiu na conta vale mais que o
cálculo). Desde a F11.4 a regra é: a movimentação substitui, entre as
estimativas do mesmo ISIN creditadas **a até 7 dias corridos**, a de
**valor mais próximo** do recebido, um para um. A janela cobre o pagamento
que cai um ou dois pregões depois da data anunciada (pagadores mensais
distam 30 dias, então não confunde dois proventos); o critério de valor
resolve a mesma companhia creditando várias parcelas no mesmo dia (a
Petrobras paga JCP e dividendo de tranches distintas numa só data). O
relatório mostra `estimated` e `recorded` lado a lado e a estimativa
substituída diz qual movimentação a substituiu (`superseded_by`).

### 3.6 Custo médio

Preço médio ponderado por carteira × ISIN, incluindo custos de aquisição,
reduzido nas vendas pelo PM vigente — a convenção da Receita Federal para
pessoa física. Lotes (FIFO/LIFO) ficam fora: não são usados no Brasil e
complicariam o modelo sem comprador.

**Premissa:** o PM fiscal é por CPF, somando todas as corretoras. O PM da
carteira só coincide com ele quando a carteira contém **todas** as posições
do CPF; a resposta chama de "PM da carteira", não de "PM fiscal", e a
documentação explica a diferença.

Custos (corretagem, emolumentos, ISS) entram pela coluna `fees` da
movimentação, se informados; **nunca são estimados**. O extrato de
negociação da B3 não os traz; a nota de corretagem traz.

### 3.7 Rentabilidade

| Medida | Definição | Observações |
| --- | --- | --- |
| Valor da carteira em t | Σ posição × fechamento em t + caixa | Sem fechamento em t (não negociou), usa o **último anterior** e conta `stale_days` por posição |
| Resultado | não realizado (valor − custo das posições abertas), realizado (vendas), proventos (recebidos ou estimados) | Em R$ e em % do custo |
| **TWR** | Encadeamento diário com fluxos no **início do dia**: `Π V_t / (V_{t−1} + F_t) − 1`, com F_t os fluxos externos de t; no primeiro dia `V_{t−1} = 0` e o denominador é o aporte | Padrão para "como o gestor foi" — independe de quando a pessoa aportou |
| **MWR (XIRR)** | Taxa que zera o VPL dos fluxos externos e do valor final, dias/365,25 | "Como o meu dinheiro foi"; bissecção com fallback declarado quando não converge |
| CAGR, volatilidade, drawdown | Sobre a série diária de TWR, reutilizando `internal/analytics` | Mesmas convenções da F7 |
| vs. benchmark | Série de TWR alinhada a CDI/BOVA11 pela F9 | Beta/correlação omitidos vs. taxas, como hoje |
| Real | TWR deflacionado pelo IPCA em meses inteiros pela F9.1 | Mesmo recorte e declaração |

Período: do primeiro dia com posição (ou `from`) até a última observação da
base (ou `to`). Instrumento sem cotação há mais de N pregões (deslistado)
continua valorizado pelo último fechamento, com aviso por posição.

## 4. Defaults recomendados (valem salvo veto)

| Tema | Default | Por quê |
| --- | --- | --- |
| Carteiras | Várias, nomeadas; `principal` criada no primeiro uso e assumida quando `--portfolio` é omitido | Custo zero de ter mais de uma; uso casual não precisa saber que existem |
| Corretora/conta | Campo texto opcional por movimentação; não há entidade "conta" | A posição fiscal é por pessoa, não por corretora; agrupar por conta é um filtro, não um modelo |
| Fonte da verdade | Movimentações; posição, caixa e custo sempre derivados | Mesmo princípio dos eventos: nada derivado é persistido |
| Edição | Não existe. Cancelar (com motivo) e criar de novo; auditoria completa | Igual aos eventos |
| Motivo | Obrigatório para cancelar; opcional para criar | Criar é registrar um fato da própria pessoa |
| Custo | Preço médio incluindo custos informados; nunca estimar custos | Convenção da Receita; estimar seria inventar |
| Caixa | Implícito (3.4), a 0 % | Honesto para quem só registra negócios, fiel para quem registra tudo |
| Proventos | Estimados pelos eventos confirmados × posição na data-com; JCP líquido do IRRF por tabela datada, demais brutos; `provento_recebido` sobrepõe | Reaproveita a F6; o caixa deve ser o da conta; o extrato real vale mais |
| Classes de ativo | `acao`, `unit`, `bdr`, `fii`, `fiagro`, `etf`, `cota`, `direito`, `recibo`, `bonus` pelo primeiro token da `especi` normalizada; BDI 10 força direito/recibo; `CI` pelo **histórico de BDIs do ISIN** com precedência 12 > 13 > 14, e cotas novas no 14 desde 28/10/2025 são `cota` (indeterminável, override manual); tabela fechada em código (§10.1); o que não casa é `desconhecida` | Classe errada induz erro fiscal (isenção por volume só vale para ações); a B3 moveu Fiagros e FIIs para o BDI 14 em 2025–2026, então o BDI da linha não basta; nunca palpite |
| Frações | ⌊⌋ + fração pendente até `venda_fracao` | É o que acontece na custódia |
| Data | Data do negócio (não liquidação D+2), inclusive para a posição na data-com | O direito ao provento é de quem comprou até a data-com |
| Quantidades | Inteiras | Custódia da B3 é em unidades inteiras |
| Dinheiro | `dec.Cents` nas movimentações; custo total em centavos; PM e rentabilidade em float64 só na resposta | Mesmo padrão do projeto |
| Revisão | Movimentações incrementam o contador global da base | Uma só noção de "a base mudou"; cursores e caches já a entendem |
| MCP | Tools de leitura da carteira **ligadas por default**, com `didi mcp --no-portfolio` para esconder | Uso pessoal; a pessoa decide se o assistente vê a carteira. Escrita por MCP: não, como em tudo |
| Imposto | **Não calcula.** Expõe os insumos: vendas por mês e classe (ações, FIIs, ETFs, BDRs), resultado realizado, PM por posição, proventos por tipo | Regras mudam (dividendos 2026), têm condições que a base não conhece (isenção por total vendido, compensação de prejuízos) e erro aqui custa caro. Mesmo espírito da ADR-0001: fatos, não juízo |
| Backup | Tabelas da carteira vão no `VACUUM INTO` como as demais | São da pessoa, na base da pessoa |

## 5. Requisitos funcionais

Continuam a numeração dos PRDs anteriores (último: RF-28).

- **RF-29** Criar, listar e descrever carteiras; `principal` implícita.
- **RF-30** Registrar movimentação por CLI com os tipos de 3.2; validar
  tipo, data (≤ última observação da base + tolerância de pregões futuros
  para compras recém-feitas), ISIN/ticker resolvido na data, quantidade
  inteira > 0, preço e custos ≥ 0; venda/saída não pode exceder a posição.
- **RF-31** Importar movimentações por CSV no formato do Didi (3 dialetos
  iguais ao `events import-csv`: `,`/`;`, BOM, datas ISO ou dd/mm/aaaa,
  vírgula decimal); atômico; idempotente por SHA-256; arquivo preservado
  em `originals/portfolio/`; dedup por (carteira, data, tipo, ISIN,
  quantidade, preço) com contagem de duplicadas.
- **RF-32** Importar o **extrato de negociação da Área do Investidor da B3**
  (XLSX/CSV baixado manualmente pela pessoa), mapeando colunas para o
  modelo; colunas e nomes confirmados contra um arquivo real na
  implementação, com teste sintético; sem custos (o extrato não traz).
- **RF-33** Cancelar movimentação com motivo; nada é apagado; auditoria.
- **RF-34** Posição em uma data: por ISIN, ticker atual, quantidade, custo
  total, PM, frações pendentes, último fechamento e `stale_days`, valor,
  resultado não realizado; totais e caixa; `events_applied`.
- **RF-35** Extrato: movimentações e eventos aplicados em ordem, com caixa
  acumulado e fluxos externos (explícitos e implícitos).
- **RF-36** Proventos: estimados e registrados por evento, com
  `estimated`/`recorded`, por período e por tipo.
- **RF-37** Rentabilidade: série diária de valor e TWR; resumo com TWR,
  MWR, CAGR, vol, drawdown, resultado por componente; `flows` declarados;
  `notes` com as convenções (caixa a 0 %, JCP líquido, bruto nos demais).
- **RF-38** Comparação com benchmark e retorno real reaproveitando F9/F9.1
  sobre a série de TWR.
- **RF-39** Vendas por mês e classe (§10.1: `acao`, `unit`, `bdr`, `fii`,
  `fiagro`, `etf`, `cota`, `direito`, `recibo`, `bonus`, `desconhecida`), com resultado
  realizado — insumo, não imposto (declarado em `notes`).
- **RF-40** Portas: CLI, MCP (leitura), HTTP (leitura), `pkg/didi`; CSV
  (`--csv`/`format=csv`) nas respostas tabulares.
- **RF-41** `didi status` e `get_coverage` ganham um bloco de carteira
  (quantas, movimentações, primeira/última data) sem expor valores.
- **RF-42** Importar o **extrato de Movimentação da Área do Investidor**
  (mesmo `--format b3`, detectado pelo cabeçalho): proventos recebidos
  viram `provento_recebido`; liquidações, transferências, eventos sobre
  ações, frações e subscrições seguem a regra de conciliação de §7.4 —
  nada que a base já aplica é lançado duas vezes, e toda linha não
  importada é listada com o motivo.

## 6. Interfaces

### 6.1 CLI

```sh
didi portfolio create filhos --desc "Carteira dos filhos"
didi portfolio list

didi portfolio add compra PETR4 100 @ 36.50 --date 2024-03-05 --fees 4.90 [--account XP] [--note "..."]
didi portfolio add venda  PETR4  50 @ 40.10 --date 2024-09-12 --fees 4.90
didi portfolio add aporte 5000 --date 2024-03-01
didi portfolio add provento PETR4 --date 2024-08-21 --value 112.35 --note "JCP líquido no extrato"
didi portfolio add fracao MGLU3 --event 812 --value 7.13 --date 2024-07-02
didi portfolio import movimentos.csv [--format didi|b3] [--reason "..."]
didi portfolio import movimentacao-2025.xlsx --format b3 [--with-trades]   # extrato de Movimentação: proventos, transferências, frações; conciliação em §7.4
didi portfolio cancel 17 --reason "lançado em dobro"

didi portfolio positions [--portfolio filhos] [--at 2024-12-30]
didi portfolio statement --from 2024-01-01
didi portfolio income --from 2024-01-01 [--by month|type|isin]
didi portfolio performance --from 2024-01-01 [--benchmark CDI|BOVA11] [--real] [--rolling]
didi portfolio sales --year 2024                        # vendas por mês e classe, resultado realizado
didi portfolio classes                                  # classe de cada ISIN do livro (regra ou override)
didi portfolio class XBIT11 etf --note "prospecto"      # fixa a classe de uma cota indeterminada; --unset desfaz
```

`--portfolio` global ao subcomando; `--json`, `--csv`, `--locale` como
hoje. Erros de validação citam linha e coluna no CSV.

### 6.2 CSV do Didi

```csv
date,type,codneg,quantity,price,fees,value,account,note
2024-03-05,compra,PETR4,100,36.50,4.90,,XP,
2024-09-12,venda,PETR4,50,40.10,4.90,,XP,
2024-03-01,aporte,,,,,5000.00,,
2024-08-21,provento_recebido,PETR4,,,,112.35,XP,JCP líquido
```

`isin` pode substituir `codneg`; `value` é obrigatório para `aporte`,
`retirada`, `provento_recebido`, `venda_fracao` e `transferencia_entrada`
(custo), ignorado nos demais (o Didi calcula `quantity × price ± fees`).

### 6.3 MCP (leitura)

`get_portfolio_positions`, `get_portfolio_performance`,
`get_portfolio_income`, `get_portfolio_statement` — todas com
`AdviceCaveat` e um aviso próprio: *"valores derivados de movimentações
registradas pela pessoa; estimativas de proventos e aportes implícitos
são declarados como tais"*. Nenhuma tool de escrita.

### 6.4 HTTP e Go

`GET /v1/portfolio/{positions,performance,income,statement,sales}` com
`portfolio=` opcional; `Client.Portfolio*` em `pkg/didi` com os mesmos
parâmetros. Escrita só pela CLI e por `pkg/didi` (a plataforma no mesmo
processo precisa registrar movimentações).

## 7. Fatias de entrega

| Fatia | Entrega | Verificação |
| --- | --- | --- |
| **F11.1 — Livro e posição** | Schema v4 (`portfolios`, `movements`, `movement_changes`); `portfolio create/list/add/cancel/import --format didi`; `positions` e `statement` com eventos sobre ações aplicados, frações, caixa implícito | Carteira sintética com compra, split 2:1, venda, bonificação com fração: PM e quantidade conferem à mão; base real: PETR4/MGLU3/HGLG11 com eventos já confirmados |
| **F11.2 — Rentabilidade** | `income`, `performance` (TWR, MWR, analytics, benchmark, real), bloco em `status`/`get_coverage`, tools MCP, rotas HTTP, `pkg/didi` | TWR de carteira de um ativo sem fluxos = retorno da série ajustada (modo `all`) do mesmo período; MWR com um aporte e um saque confere com planilha; roteiro MCP "minha carteira rendeu quanto vs CDI?" |
| **F11.3 — Extrato B3 e vendas** | `import --format b3` (extrato de negociação), `sales` por mês/classe | Arquivo real da Área do Investidor importa sem conversão; reimportar é `noop`; `sales` bate com o extrato |
| **F11.4 — Extrato de Movimentação** | mesmo `--format b3`, detectado pelo cabeçalho: proventos recebidos, transferências de saída, leilão de frações; conciliação com os eventos da base (§7.4) | Extrato sintético com provento com e sem evento, liquidação, par de transferência, desdobro com e sem evento, leilão de fração, Tesouro; na cópia da base real, proventos registrados substituem as estimativas sem dobrar o caixa |

F11.1 é o tracer bullet; nada da F11.2 precisa ser decidido para começá-la.

### 7.1 F11.1 — entregue em 08/11/2026

Decisões tomadas na implementação, dentro dos defaults:

- **Validação pelo livro inteiro.** Toda escrita (add, import, cancel)
  replica o livro dentro da própria transação, do início até a última
  movimentação; uma venda retroativa que deixe uma venda posterior acima da
  posição é rejeitada, e cancelar uma compra que sustentava uma venda (ou
  uma venda de fração cujo evento deixaria de gerar fração) é recusado com
  a causa.
- **Retirada acima do caixa é erro**, não aporte implícito: o implícito
  existe para cobrir compras, não saques.
- **Custo da fração.** Na data ex, a parte fracionária leva sua fatia do
  custo (`custo × fração ÷ quantidade nova`) para a pendência; a posição
  inteira fica com o resto; `venda_fracao` realiza `valor − custo da
  fração`.
- **Duplicatas no CSV** são comparadas só com movimentações **de fora do
  arquivo** (mesma carteira, data, tipo, ISIN, quantidade, preço, valor);
  duas linhas iguais no mesmo arquivo são dois preenchimentos da mesma
  ordem e entram ambas.
- **Sufixo F.** Um ticker do mercado fracionário (`PETR4F`) que não exista
  na base (só o lote-padrão é persistido) resolve para o ISIN de `PETR4`.
- **Data de referência** default de `positions`/`statement`: última
  observação da base.
- **Proventos sem data de pagamento** (parte dos formulários da CVM) são
  creditados na data ex, com a descrição dizendo isso.
- A estimativa de proventos herda a qualidade da base de eventos: pares
  quase-duplicados ainda `confirmado` (ex.: PETR4 #3564/#3738, #3903/#3950
  com valores 0,1 % diferentes) contam duas vezes até serem resolvidos em
  `didi events dedup`/`cancel`. **Resolvido em 09/11/2026** pela regra de
  reapresentação entre protocolos do PRD-F6 §6: a importação e
  `didi events dedup` cancelam a linha da versão anterior do mesmo ato
  (279 na base real), e só os pares que a regra não decide ficam para
  revisão manual.

### 7.2 F11.2 — entregue em 08/11/2026

Decisões tomadas na implementação, dentro dos defaults:

- **Data-base.** A série de TWR começa com índice 1 no **pregão anterior**
  ao primeiro dia medido (`base_date`); o primeiro dia medido é a primeira
  movimentação ou `from`, o que vier depois. Com `from` posterior à primeira
  movimentação, o valor da carteira na data-base entra como fluxo inicial do
  MWR. `from` anterior à primeira movimentação é recortado com aviso.
- **Calendário** = datas com observação na base; uma movimentação datada
  fora dele é aplicada no pregão seguinte. Cada posição vale pelo último
  fechamento até o dia (carry-forward); aviso por posição com cotação
  defasada > 10 dias úteis ou sem cotação na data final.
- **Dia com denominador não positivo** (`V_{t−1} + F_t ≤ 0`, possível em
  `--cash-mode none` quando uma venda supera o valor de abertura) tem
  retorno 0 e aviso, em vez de um fator sem sentido.
- **MWR** por bissecção em (−99 %, +1000 %), 200 iterações; sem mudança de
  sinal ou sem raiz no intervalo, `mwr` é omitido e `mwr_note` diz por quê.
- **Componentes do resultado.** `total = valor final − valor inicial −
  fluxos líquidos`; `realized` e `income` são deltas do livro; `unrealized`
  é o **residual**, então carrega também o efeito de frações pendentes e de
  bonificações com custo atribuído. Em `--cash-mode none`, `income` é zero
  (saiu como fluxo).
- **Transferências em espécie** (`transferencia_entrada`/`saida`) são
  fluxos externos ao **custo** registrado/baixado, marcados `in_kind`;
  ignorá-las faria o TWR ler uma entrada de custódia como ganho. Em
  `positions` aparecem como `transfers_in`/`transfers_out`, fora de
  `deposits`/`withdrawals`.
- **Benchmark e real** alinham na data-base e nas datas comuns: se a série
  de referência termina antes da base de cotações (CDI publicado até D−1),
  a comparação cobre até a última data comum e a resposta diz qual
  (`benchmark.from/to`, `observations`). O real usa a janela recortada ao
  último IPCA publicado e informa o nominal **dessa** janela, não o TWR
  total.
- **Proventos genéricos** (`provento_dinheiro`, a CVM não disse se é
  dividendo ou JCP) entram brutos com um aviso agregado (§3.5).
- **Estimativa substituída** por `provento_recebido` continua listada em
  `income` com `superseded=true`, fora dos totais.
- **`pkg/didi` escreve na carteira** (`AddMovement`, `CancelMovement`,
  `CreatePortfolio`, `ImportPortfolioCSV`); MCP e HTTP continuam só
  leitura. `--no-portfolio` existe em `mcp` e em `serve`; `serve
  --allow-remote` sem `--no-portfolio` avisa que a carteira vai junto.
- Validado na cópia da base real: identidade do resultado fecha ao centavo;
  TWR da carteira (+35,5 %, 670 pregões) abaixo do CDI (+39,2 %) por causa
  do caixa a 0 %; em `none` a carteira acompanha o BOVA11 (beta 0,76).

Fora da F11.2: tabela de classes, extrato B3 e `sales` (F11.3).

### 7.3 F11.3 — entregue em 09/11/2026

- **Extrato B3** (`import --format b3`): xlsx (leitor mínimo em
  `internal/xlsx`, só stdlib: sharedStrings, inlineStr, números, datas
  seriais) ou csv `;`. Colunas casadas sem acento/caixa: `Data do Negócio`,
  `Tipo de Movimentação`, `Mercado`, `Prazo/Vencimento`, `Instituição`,
  `Código de Negociação`, `Quantidade`, `Preço`, `Valor`. **Nenhum arquivo
  real estava disponível na implementação**: o layout veio da documentação
  pública e de exportações conhecidas; a primeira importação real confirma ou
  falha com a lista das colunas desconhecidas (risco #2, nunca adivinhar).
- Só `Compra`/`Venda` nos mercados **à vista** e **fracionário** entram
  (`PETR4F` resolve pelo ISIN do lote padrão; nota `mercado fracionário`).
  Linhas de outros mercados (opções, termo) são **puladas e listadas**
  (`skipped_lines`), não rejeitam o arquivo; tipo desconhecido rejeita.
  `Instituição` vira `account`; `Valor` só confere `quantidade × preço`
  (aviso se divergir). Sem custos: aviso fixo, `fees_informed=false`.
- Extrato de **Movimentação** (`Entrada/Saída`, `Movimentação`, `Produto`)
  é reconhecido e recusado com mensagem; fica como candidato a fatia
  futura (traria `provento_recebido` e transferências, mas duplica eventos
  que a base já aplica — precisa de regra de conciliação antes).
- Origem `b3_extrato`, `kind=portfolio_b3` nos imports; mesma
  idempotência (SHA-256 → `noop`) e dedup por (carteira, data, tipo, ISIN,
  quantidade, preço) da F11.1, então extratos de períodos sobrepostos podem
  ser importados em sequência.
- **Tabela de classes** (§10.1) em `internal/portfolio/classes.go`, com
  teste sobre os pares e os casos nomeados. Reconferida contra a base de
  06/11/2026 antes de codificar: mesmos tokens × BDIs; 61 cotas novas no 14;
  VHFA11 (13 → 12 → 14) = `fii` pela precedência. Override manual em
  **schema v5** (`asset_classes`: isin, classe, nota, revisão) — fato
  declarado pela pessoa, não valor derivado, por isso persistido; bump de
  revisão porque `sales` depende dele. `didi portfolio classes` lista os
  ISINs do livro com fonte (`rule`/`override`), tokens, BDIs e regra; `didi
  portfolio class TICKER [CLASSE] [--note] [--unset]` consulta, fixa e
  desfaz. Achado: os exemplos de ETF de renda fixa citados no §10.1
  (IMAB11, B5P211) **não existem na base**; o aviso de `etf` ficou genérico.
- **`sales`** (`--year` ou `--from/--to`): um item por `venda` e
  `venda_fracao` gravado pelo próprio replay (bruto, custos informados,
  líquido, custo médio baixado, resultado), somado por mês e por classe e
  no total; `classes` dos ISINs vendidos na resposta; avisos de `cota`,
  `etf` e `desconhecida`; `notes` dizem que é insumo, não imposto. O
  realizado do período bate com `positions`.
- Portas: tool MCP `get_portfolio_sales` (16 tools, mesmos avisos), rotas
  `GET /v1/portfolio/sales` e `/v1/portfolio/classes` (csv em ambas),
  `pkg/didi` (`ImportPortfolio`, `PortfolioSales`, `PortfolioClasses`,
  `AssetClassOf`, `SetAssetClass`, `UnsetAssetClass`); `ImportPortfolioCSV`
  mantido.

### 7.4 F11.4 — Extrato de Movimentação (regra de conciliação) — entregue em 09/11/2026

O extrato de **Movimentação** da Área do Investidor (`Entrada/Saída`,
`Data`, `Movimentação`, `Produto`, `Instituição`, `Quantidade`, `Preço
unitário`, `Valor da Operação`) lista tudo o que passou pela custódia:
liquidação dos negócios, proventos, eventos sobre ações, transferências,
frações, subscrições, renda fixa e Tesouro. Quase tudo isso a base **já
aplica** por outra via (eventos confirmados) ou **já importou** (extrato de
Negociação), então importar o arquivo linha a linha dobraria posição e
caixa. A regra, por tipo de linha (coluna `Movimentação`, sem acento/caixa):

| Linha | Regra | Resultado |
| --- | --- | --- |
| `Dividendo`, `Juros Sobre Capital Próprio`, `Rendimento` (também com sufixo `- Transferido`), crédito | Vira `provento_recebido` na data do crédito, com o `Valor da Operação` (já líquido no caso do JCP); a nota guarda o tipo, a quantidade e o unitário do extrato | Substitui a estimativa do evento (mesmo ISIN, até 7 dias, valor mais próximo, §3.5). **Avisos:** linha sem estimativa casada (a base não tem o evento, ou não tinha posição na data-com) e quantidade do extrato ≠ posição do livro na data-com (faltam movimentações) |
| Mesmos tipos, débito | Estorno não modelado | Pulada e listada |
| `Transferência - Liquidação` | É a liquidação (D+2) de uma compra/venda que o extrato de Negociação traz com a data do negócio. **Default: pulada e contada.** Com `--with-trades`, crédito vira `compra` e débito vira `venda` **na data de liquidação**, com nota declarando isso; uma compra/venda igual (ISIN, quantidade, preço) nos 5 dias anteriores conta como duplicada | Quem só tem o extrato de Movimentação consegue a posição, sabendo que as datas são as de liquidação |
| `Transferência` (custódia) | Par débito + crédito de mesmo ISIN, data e quantidade = troca de corretora: posição não muda, **pulada**. Débito sem par vira `transferencia_saida`. Crédito sem par precisa do custo de aquisição, que o extrato não traz | Crédito sem par é pulado com a instrução (`add transferencia_entrada --value`) |
| `Desdobro`, `Grupamento`, `Bonificação em Ativos` | Nunca viram movimentação: a base aplica o evento confirmado na data ex. A linha é **conciliada** com os eventos do ISIN do mesmo tipo com data ex a até 10 dias | Confirmado → `reconciled`; `proposto` → aviso para confirmar; nenhum → aviso de que a base não tem o evento (risco #3) |
| `Fração em Ativos` | A fração já fica pendente no evento | Pulada (informativa) |
| `Leilão de Fração`, crédito | Vira `venda_fracao` da fração pendente **mais antiga** do ISIN com data ex ≤ data da linha, depois que as demais linhas do arquivo entraram | Sem fração pendente → pulada com instrução |
| `Atualização`, `Incorporação`, `Cisão` | Reorganizações sem evento na base | Puladas com aviso para conferir a posição |
| `Direito de Subscrição`, `Direitos de Subscrição - Não Exercido`, `Cessão de Direitos*`, `Recibo de Subscrição`, `Solicitação de Subscrição` | Direitos e recibos não entram no modelo; a `subscricao` é registrada quando as ações são creditadas | Puladas com instrução |
| `Produto` que não resolve para ISIN da base na data (Tesouro, CDB, LCI, fundos fora da B3) | Fora do escopo (§9) | Puladas como "produto fora da base" |
| Qualquer outra (`Empréstimo`, `Resgate`, `Amortização`, `Vencimento`, `Compra`/`Venda` de Tesouro…) | Fora do modelo | Puladas e listadas |

Princípios: coluna desconhecida **rejeita** o arquivo (risco #2); linha
desconhecida **não** rejeita, porque este extrato é um catálogo aberto —
ela é listada em `skipped_lines`; nada é estimado (a data de liquidação é
declarada, não convertida em data do negócio); idempotência por SHA-256 e
dedup por (carteira, data, tipo, ISIN, quantidade, preço, valor) como nos
demais formatos, então extratos de períodos sobrepostos entram em
sequência. `--format b3` serve aos dois extratos: o cabeçalho decide
(`Data do Negócio` → Negociação; `Entrada/Saída`+`Movimentação`+`Produto`
→ Movimentação); `kind` nos imports: `portfolio_b3` e `portfolio_b3mov`.

**Layout não confirmado contra arquivo real** (mesma situação da F11.3):
colunas e valores da coluna `Movimentação` vieram de exportações
conhecidas; um valor novo cai em "fora do modelo" e aparece na lista, uma
coluna nova rejeita com a lista das desconhecidas.

Implementação: `internal/portfolio/importb3mov.go` (adaptador e
conciliação), `detectB3` em `importb3.go` (cabeçalho decide o extrato),
`matchRecorded` em `ledger.go` (substituição por valor, com passada seca do
replay). Validado na cópia da base real em 09/11/2026: o JCP de 111,11 de
20/03/2025 casou com a estimativa de 130,71 e não com a parcela de 2,11 do
mesmo dia — a regra "mesma data primeiro" da primeira versão escolhia a
parcela errada, e por isso virou "valor mais próximo em 7 dias".

## 8. Aceite

| Cenário | Verificável |
| --- | --- |
| Compra 100 @ 10 + 5 de custos; split 2:1; venda 50 @ 6 | Custo 1.005 e PM 10,05 → após o split 200 ações, PM 5,025; após a venda posição 150, custo 1.005 − 251,25 = 753,75, realizado 300 − 251,25 = 48,75 (sem custos de venda) |
| Bonificação 10 % sobre 105 ações | +10 ações, fração pendente 0,5 até `venda_fracao`; custo +10 × valor atribuído ou +0 com aviso |
| Venda acima da posição | Erro com a posição disponível na data |
| Só compras registradas, dividendo confirmado na base | Caixa = dividendo estimado; fluxo implícito igual à soma das compras; TWR e MWR calculados; `notes` cita caixa implícito e proventos estimados |
| Carteira = 1 ativo, 1 compra ao fechamento, sem custos nem proventos | TWR == retorno da série bruta do período; com proventos confirmados, ≈ retorno ajustado (`all`) |
| Mesmo CSV duas vezes | `noop`; linha nova em arquivo novo cria só ela |
| Cancelar movimentação | Some das posições; permanece no extrato como `cancelado` com motivo; auditoria tem antes/depois |
| MCP | `didi mcp --no-portfolio` não lista as tools; com elas, assistente responde "quanto rendeu minha carteira em 2024 vs CDI?" com `get_portfolio_performance`, citando estimativas e implícitos |

## 9. Fora do escopo

Cálculo de imposto (DARF, isenções, compensação de prejuízos, IR sobre
dividendos 2026+), posição vendida, day-trade, aluguel, opções e termo,
renda fixa, moeda estrangeira, cotas de fundos fora da B3, preços de
mercado em tempo real, importação automática de corretoras (não há API
aberta), alocação-alvo e rebalanceamento sugerido (ADR-0001).

## 10. Riscos e decisões em aberto

| # | Questão | Proposta | Bloqueia? |
| --- | --- | --- | --- |
| 1 | **Caixa implícito** pode surpreender quem espera "rentabilidade só dos ativos" | Expor `--cash-mode implicit|none`: em `none`, proventos são fluxo externo de saída e cada compra é aporte | Não; default decidido acima, flag na F11.2 |
| 2 | Extrato da B3 muda de layout sem aviso | Adapter isolado, teste sintético, mensagem clara de coluna desconhecida; nunca adivinhar | Não |
| 3 | Eventos sobre ações **não confirmados** na base (cobertura da F6 é parcial) deixam a posição errada | Aviso quando o detector tem `proposto` para um ISIN em carteira; a pessoa confirma pelo fluxo da F6 | Não |
| 4 | Bonificação sem valor atribuído no evento | Custo zero com aviso + movimentação manual de ajuste | Não |
| 5 | Privacidade: a carteira passa a existir no mesmo arquivo que vai para o MCP e para a API HTTP | `--no-portfolio` no MCP; HTTP já é só loopback; documentar | Não |
| 6 | Imposto é a próxima pergunta natural ("quanto devo de DARF?") | Fora desta fase; se vier, ADR própria antes de código | — |
| 7 | **Tabela de classes** (`especi` × `codbdi` → classe) não existia em nenhum documento | Fixada abaixo a partir dos pares reais da base em 08/11/2026; **reconferida e implementada em 09/11/2026** (F11.3, §7.3) | Resolvida |
| 8 | Alíquota de IRRF do JCP muda por lei | Tabela datada no código com teste por data; `notes` cita a vigência usada | Não |

Nenhuma bloqueia o início da F11.1.

### 10.1 Tabela de classes (item 7)

Levantada da base real (4.173 instrumentos do mercado à vista, 2021–2026).
A especificação (`especi`) traz o **tipo** no primeiro token, seguido de
sufixos de segmento (`NM`, `N1`, `N2`, `MA`, `MB`) ou de direitos (`ED`,
`EB`, `ER`, `EA`, `ATZ`), às vezes com espaços à direita e variantes com
`*` (`DIR*PRE`, `BNS*PRE`). Normalização: `trim`, cortar em `*`, primeiro
token. O mesmo tipo aparece sob vários BDIs (ON em 02, 07, 08, 10, 58; DRN
em 02 e 34; DRE em 02 e 36; DR1–3 em 02 e 35), então o BDI **não** define a
classe — só desdobra `CI`.

**Fato que muda a regra para cotas:** a B3 **reclassificou Fiagros e FIIs
para o BDI 14** a partir de 28/10/2025 (XPCA11 e SNAG11 saíram do 13 em
30/10/2025; BTRA11 e BTAL11 saíram do 12 em nov/2025 e fev/2026). Em
08/11/2026, 45 ISINs de cotas aparecem em mais de um BDI, só 3 ainda têm
observação no BDI 13 em 2026 e o BDI 58 é transitório (ESUD11 passou por
14 e 58; HSRE11 por 58 e 12). O BDI 14 **não é "ETF"**: reúne ETFs,
Fiagros e parte dos FIIs. Por isso a classe de `CI` usa o **histórico do
ISIN** com precedência, não o BDI da linha.

| Regra (nesta ordem) | BDIs vistos | Classe |
| --- | --- | --- |
| BDI 10 com primeiro token `DIR` | 10 | `direito` |
| BDI 10 com qualquer outro token (recibos de subscrição: `ON REC NM`, `PN REC NN2`; tickers terminados em 9 ou 10, como BBDC10, ESPA9) | 10 | `recibo` |
| `DIR` fora do BDI 10 | 12, 13, 35 | `direito` |
| `ON`, `PN`, `PNA`–`PNF` | 02, 07, 08, 58 | `acao` |
| `UNT` | 02, 08, 35 | `unit` |
| `DRN`, `DRE`, `DR1`, `DR2`, `DR3` | 02, 34, 35, 36 | `bdr` |
| `CI` e o ISIN **alguma vez** esteve no BDI 12 | 12 (→ 14, 58) | `fii` |
| `CI`, nunca no 12, alguma vez no 13 | 13 (→ 14) | `fiagro` |
| `CI`, nunca no 12 nem no 13, primeira observação no 14 **antes de 28/10/2025** | 14 | `etf` — aviso: ETFs de renda fixa (IMAB11, B5P211…) têm tributação própria e não se distinguem na base (200 ISINs em 08/11/2026) |
| `CI`, nunca no 12 nem no 13, primeira observação no 14 **em ou após 28/10/2025** | 14 | `cota` — tipo **não determinável pela base**: desde a reclassificação o BDI 14 recebe ETFs (XBIT11, SPXH11, GDIV11) e fundos com cara de Fiagro ou FII (HCRA20, OBRA11, PRAF11, ROCA11, REAL11…) lado a lado; 61 ISINs em 08/11/2026, e a lista só cresce. A pessoa fixa a classe por tabela manual (mecanismo a definir na F11.3) |
| `CI` só em 05 ou 58 | 05, 58 | `desconhecida` |
| `BNS` | 22 | `bonus` |
| `FIDC`, `FID`, `CPA`, `TPR`, `IBO/`, `SML)` e qualquer outro | 02, 08, 14, 58 | `desconhecida` |

Com a precedência, resta **um** ISIN ambíguo (VHFA11, `BRVHFACTF008`,
que passou por 12, 13 e 14) — classificado como `fii` pela regra, com o
histórico declarado. Nenhum ETF conhecido é afetado: ETF nunca aparece em
12 ou 13. Um ISIN que, fora de `CI`, caia em mais de uma classe é
`desconhecida` com aviso. A tabela vive em código com teste sobre estes
pares e sobre os casos XPCA11, BTRA11, ESUD11, VHFA11 e BBDC10; novo tipo
na fonte cai em `desconhecida` até ser classificado aqui. **Reconferida em
09/11/2026** contra a base de 06/11/2026 (mesmos pares; 61 cotas novas no
BDI 14) e implementada em `internal/portfolio/classes.go` (§7.3); o
override manual vive em `asset_classes` (schema v5). A B3 pode mover BDIs
de novo: `didi portfolio classes` mostra os BDIs vistos por ISIN.

## 11. Decisões que merecem ADR

1. **Custo médio, caixa implícito e imposto fora do cálculo**: são as três
   escolhas que, revertidas depois, invalidam números já mostrados à
   pessoa. Registrar contexto, alternativas (lotes; sem caixa; calcular IR)
   e consequências antes da F11.1.
2. **Carteira visível ao assistente por default**: é uma decisão de
   privacidade, não técnica.

Ambas estão em [ADR-0002](adr/0002-carteira-custo-caixa-imposto.md)
(**aceita** em 08/11/2026), decisões D1–D4. A F11.1 está liberada.

## 12. Glossário

- **Data do negócio**: dia em que a ordem foi executada; a liquidação
  financeira ocorre em D+2 e não é usada aqui.
- **PM**: preço médio de aquisição, custo total ÷ quantidade.
- **TWR**: retorno ponderado pelo tempo; neutraliza o momento dos aportes.
- **MWR/XIRR**: retorno ponderado pelo dinheiro; taxa interna dos fluxos.
- **Fluxo externo**: dinheiro que entra ou sai da carteira (aporte,
  retirada), explícito ou implícito.
- **Fração pendente**: parte não inteira de quantidade gerada por evento
  sobre ações, até a venda em leilão.
