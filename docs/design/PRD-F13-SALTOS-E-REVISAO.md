# Didi — Fase 13: saltos sem evento e revisão em lote

**Status:** aceito (15/11/2026), 4ª versão, depois de três rodadas de revisão; §9 acrescentado na implementação da F13.1 e aceito em 21/11/2026 · **Data:** 15/11/2026  
**Base:** [PRD-F6](PRD-F6-EVENTOS.md) (RF-14 detector, RF-15 confirmação),
[PRD-F8](PRD-F8-SINAIS.md), [PRD-F11](PRD-F11-CARTEIRA.md),
[PRD-F12](PRD-F12-TRIAGEM.md), [ADR-0001](adr/0001-recomendacoes.md).  
**Issues:** [#2](https://github.com/phbpx/didi/issues/2) (aviso) e
[#1](https://github.com/phbpx/didi/issues/1) (revisão em lote). A
[#3](https://github.com/phbpx/didi/issues/3) (yield ajustado) fica para depois
desta fase.

> **Histórico.** O documento passou por três rodadas de revisão contra o
> código, com as medições refeitas nas duas primeiras. O §8 lista o que cada
> ponto virou. As mudanças de desenho desde a 1ª versão: a carteira entrou no aviso e no lote; a
> classificação da proposta passou a ser **gravada e regravada** pelo
> detector, em vez de recalculada na leitura (acabam as "duas verdades"); o
> aviso deixou de afirmar que a estatística está errada; a rejeição em lote
> ficou restrita; e a passada do detector passou a rodar também depois de
> escritas em eventos.

## 1. Problema

Desdobramentos, grupamentos e bonificações não têm fonte estruturada. O
desenho da F6 foi: um detector de saltos de preço **propõe**, uma pessoa
**confirma**, e só o confirmado entra na série ajustada e na carteira. O
desenho está certo; o que falhou foi o uso:

- o detector só roda quando alguém pede (`didi events detect`), e nada lembra
  de pedir;
- confirmar é um comando por evento, e uma base de cinco anos tem centenas;
- enquanto ninguém confirma, a série "ajustada" de um papel desdobrado é a
  série bruta e a quantidade em carteira é a antiga, e **nada avisa**.
  Retorno, CAGR, drawdown, sinais, triagem, comparação com benchmark,
  posição e preço médio saem errados com a mesma cara dos certos.

## 2. O que foi medido

Numa base com cotações de 2021 a 2026, em 15/11/2026.

| Medida | Valor |
| --- | --- |
| Eventos sobre ações confirmados na base | 4 (todos manuais) |
| Propostas do detector, base inteira | 1.791 |
| Tempo do detector na base inteira (1,86 M de observações) | 1,2 s |
| B3SA3 desde 2021, sem o desdobramento de 1:3 | retorno −72 %, queda máxima −85 % |
| B3SA3 desde 2021, com o desdobramento confirmado | retorno −16 %, queda máxima −54 % |
| Ações do universo com queda > 60 % desde o pico e volume mínimo | 49 de 343 |

**Universo líquido** (ações de BDI 02 negociadas recentemente): **171
propostas** detectadas na série de lote-padrão. (A issue #1 diz 182: as 9 a
mais só existem na série fracionária do mesmo ISIN, que é ruído.)

**Razão típica depende da tolerância**, e havia duas em uso (§3.2): com 2 %,
76 das 171 têm razão típica; com 4 %, 100.

**As 171 propostas pela evidência do §3.3**, com tolerância de 4 %:

| Evidência | Propostas | Avisa | Confirma em lote | Rejeita em lote |
| --- | --- | --- | --- | --- |
| `cash_explained`: queda explicada por provento em dinheiro na data ex | 7 | não | não | sim |
| `corroborated`: razão inteira, nível mantido, volume financeiro estável | 41 | sim | sim | não |
| `corroborated_by_sibling`: idem, pela outra classe do emissor | 3 | sim | sim | não |
| `typical_ratio`: razão típica com nível mantido, sem corroboração | 16 | sim | não | não |
| `level_held`: sem razão típica, nível mantido | 34 | sim | não | não |
| `price_move`: nível não mantido | 70 | não | não | sim |

**Quanto `corroborated` erra.** Das 44, reconheço 17 como desdobramentos ou
grupamentos públicos e conhecidos (B3SA3, ASAI3, BPAC11, CPLE3, CSAN3,
DIRR3, ENEV3, PRIO3, PSSA3, VAMO3, entre outros) e **uma como erro certo de
tipo**: PCAR3 em 08/2023 (razão 0,325) é a cisão do Éxito, não um
desdobramento de 1:3. As outras 26 não foram conferidas contra fonte
externa.

**O que as 50 propostas que avisam sem poder ir a lote contêm.** O volume
financeiro (10 pregões depois ÷ 10 antes) de `typical_ratio` e `level_held`:

| Volume financeiro | `typical_ratio` | `level_held` | Total |
| --- | --- | --- | --- |
| Disparou (> 2,5×) | 9 | 8 | 17 |
| Estável (0,4 a 2,5×) | 7 | 25 | 32 |
| Sumiu (< 0,4×) | 0 | 1 | 1 |

Lidas uma a uma, as 50 misturam três coisas, e **o volume não as separa**:

- eventos reais de razão fora da lista ou com volume alterado: grupamentos
  de 19:1 (AERI3), 25:1 (AVLL3), 20:1 (AZEV4), a bonificação de 40 % de
  EGIE3 em 11/2025;
- reprecificações de mercado que se mantiveram: altas de 27 % a 50 % com
  volume de 5 a 13 vezes o anterior (EUCA4, RAPT3, LOGN3, AZUL98);
- uma queda real com volume financeiro **estável**: AMER3 em 01/2023 (razão
  0,233, volume 0,7×). Se a razão fosse 0,25 em vez de 0,233, teria passado
  como `corroborated`. O teste de volume reduz o erro; não o elimina.

Consequência para o desenho: o aviso não pode afirmar que a estatística está
errada (§3.4), e nenhuma dessas 50 se resolve em lote (§3.6).

Três defeitos apareceram no caminho:

- **Proposta rejeitada volta.** `recordProposal` só considera coberto o salto
  com evento `proposto` ou `confirmado`.
- **O detector exige 20 observações depois do salto**, e a proposta só nasce
  um mês depois do evento.
- **Tolerância divergente.** O serviço usa 4 % por padrão (decisão da F6,
  depois de um grupamento real de 10:1 medido em 9,72); a CLI passa 2 % e o
  guia documenta 2 %.

## 3. Solução

A proposta do detector (`status = proposto`, `source = detector`) já é "um
salto de preço sem evento confirmado". A fase faz o detector rodar, mantém a
classificação de cada proposta em dia, avisa onde série e carteira são
usadas e permite revisar em lote só o que tem evidência forte.

### 3.1 O detector passa a rodar sozinho

Depois de toda carga que aceita cotações (`didi import`, `didi update`),
roda a **passada do detector**. `--no-detect` desliga; `didi events detect`
continua existindo e executa a mesma passada.

- **A passada varre a base inteira**, não só os instrumentos da carga. Custa
  cerca de um segundo, e é o que garante que a primeira execução depois da
  atualização do binário alcance também os papéis que não negociam mais.
- **Rejeitado não volta:** um salto com evento `proposto`, `confirmado` ou
  `rejeitado` na mesma data ex não é proposto de novo.
- **Uma série por ISIN:** o salto é procurado na série de lote-padrão; a
  fracionária (BDI 96) só é usada quando o ISIN não tem outra.
- **Sem espera:** o salto é a passagem da observação `i−1` (último dia com
  direito) para a `i` (data ex). Exigem-se 20 observações antes de `i`;
  depois, basta a própria `i`. O filtro de instrumentos passa de
  `obs_count ≥ 40` para `≥ 21`.
- O detector continua sem confirmar nada.

### 3.2 Uma tolerância e uma verdade só

- A tolerância da razão típica é **uma constante do serviço, 4 %**. A CLI
  deixa de passar 2 % por padrão, e o guia é corrigido.
- **A classificação é gravada, e regravada pela passada.** Para toda
  proposta aberta **com `source = detector`**, a passada recalcula tipo,
  fator, rótulo, evidência e os números que a decidiram (§3.3), e grava o
  que mudou, com registro `reclassified` na trilha (antes e depois) e
  incremento da revisão. A proposta do detector é uma derivação, não um
  fato de fonte: regravá-la não fere a regra de que eventos de fonte nunca
  são editados. Proposta de outra origem, e evento confirmado, rejeitado ou
  cancelado, não são tocados.
- Com isso **todo leitor usa o mesmo valor**, o que está na tabela:

| Leitor | O que lê |
| --- | --- |
| `events list`, `get_corporate_events`, `GET /v1/events` | Tipo, fator, rótulo e evidência gravados |
| Aviso (§3.4) e cobertura | Evidência gravada; a contagem por evidência é uma consulta simples, sem custo de reclassificar |
| `events review`, confirmação e rejeição (§3.6) | Os mesmos valores; na confirmação, tipo e fator gravados valem, salvo `--type` e `--factor` |
| Conciliação do extrato da B3 (`importb3mov`) | Hoje procura evento **do mesmo tipo** que a linha do extrato, e por isso diz "a base não tem evento" quando a proposta existe com outro tipo ou sem fator. Passa a procurar qualquer evento sobre ações do ISIN na janela de datas, nos status `confirmado`, `proposto` **e `rejeitado`**, compara o fator quando há e informa a divergência de tipo em vez da ausência. Um evento `rejeitado` que casa com uma linha de desdobro, grupamento ou bonificação do extrato ganha mensagem própria: o extrato indica que a rejeição pode ter sido um erro |
| `recordProposal` | Qualquer evento sobre ações do ISIN na data ex, em qualquer dos três status |

- **Quando a passada roda.** A evidência depende de duas coisas que mudam
  em momentos diferentes: as observações, que só mudam com carga de
  cotações, e os eventos (um provento confirmado decide `cash_explained`; o
  estado da outra classe decide `corroborated_by_sibling`). Por isso a
  passada roda **depois de toda carga de cotações e depois de toda escrita
  em eventos**: importação de documentos e de CSV, `add`, `replace`,
  `confirm`, `reject`, `cancel`, `dedup`, `distinct` e `undo-batch`.
- **Uma passada por comando.** Um `didi import` com vários arquivos, um
  `didi update` com cotações e eventos, ou uma confirmação em lote rodam a
  passada uma vez, no fim.
- Com `--no-detect` a classificação fica como estava até a próxima passada;
  a resposta de `review` traz a data da última.
- Propostas antigas, feitas com 2 %, são regravadas na primeira passada. É
  uma migração, feita pelo próprio detector e registrada na trilha.

### 3.3 Evidência

Os nomes descrevem o que os dados mostram; não há letras nem ordem de
mérito, para que ninguém leia a evidência como qualidade do papel.

Medidas:

- **razão** `r`: abertura (ou fechamento) da data ex ÷ fechamento anterior;
- **nível mantido**: média dos fechamentos dos 5 pregões a partir da data
  ex ÷ média dos 5 anteriores fica a até 15 % de `r`. Com menos de 5
  pregões depois, usa os que houver;
- **volume financeiro estável**: média do volume financeiro dos pregões a
  partir da data ex ÷ média dos 10 anteriores entre 0,4 e 2,5. Usa até 10
  pregões depois e **exige pelo menos 5**;
- **razão inteira**: razão típica do tipo `1:n` ou `n:1`, com `n ≥ 2`. As
  razões de bonificação (+5 % a +50 %, +33 %) não contam: nessa faixa uma
  queda de mercado ou um provento extraordinário casam com a mesma razão.

| Evidência (`evidence`) | Condição |
| --- | --- |
| `cash_explained` | Há provento em dinheiro confirmado com a mesma data ex e ele explica a queda (1 − provento ÷ fechamento anterior a até 10 % de `r`) |
| `corroborated` | Razão inteira, nível mantido e volume financeiro estável (portanto, ao menos 5 pregões depois) |
| `corroborated_by_sibling` | Razão inteira e nível mantido, e outro instrumento **do mesmo emissor** (mesmas posições 3 a 6 do ISIN) tem, na mesma data ex e com **a mesma razão típica**, uma proposta `corroborated` por conta própria **ou um evento sobre ações já confirmado** |
| `typical_ratio` | Razão típica e nível mantido, sem as condições acima |
| `level_held` | Sem razão típica, nível mantido |
| `price_move` | Nível não mantido |

A outra classe só corrobora quando ela mesma passou no teste de volume ou
já foi confirmada por uma pessoa: ON e PN caindo juntas pelo mesmo motivo
não são evidência independente. Confirmar a ON sozinha não tira a
corroboração da PN, porque um evento confirmado vale mais que uma proposta.
Uma outra classe **rejeitada** não corrobora.

### 3.4 O aviso (issue #2)

**Contam** as propostas abertas com evidência `corroborated`,
`corroborated_by_sibling`, `typical_ratio` ou `level_held`: tudo em que o
preço mudou de patamar sem evento que explique. `price_move` e
`cash_explained` não contam.

| Onde | O que entra |
| --- | --- |
| `indicators`, `compare`, `real`, `adjusted` | Campo `unexplained_jumps`: os saltos que contam **dentro da janela usada**, cada um com data ex, razão, evidência, volume financeiro relativo e id da proposta |
| `signals` | O mesmo campo, sobre **toda a série**, e um sinal escalar, `unexplained_jump_count` (unidade `count`; janela "desde a primeira observação"; fonte `events`) |
| `screen` | `unexplained_jump_count` entra nas colunas de contexto, e o `summary` conta os papéis do resultado com salto em aberto. Como é sinal escalar, quem chama pode exigir `unexplained_jump_count=0` |
| Carteira: `positions`, `performance`, `income`, `statement`, `sales` | Em `warnings`, cada papel do livro com salto em aberto **e posição na data ex**: a quantidade, o preço médio e os proventos estimados daquele papel podem estar errados. Quem vendeu tudo antes do salto não é avisado |
| Cobertura de eventos | `known_gaps` ganha a lacuna enquanto houver proposta que conte, com a contagem por evidência |

- **O texto do aviso é condicional.** As 50 propostas que avisam sem
  corroboração misturam eventos e reprecificações de mercado (§2), e a
  ferramenta não sabe qual é qual. A nota diz: "há um salto de preço sem
  evento confirmado; se foi um evento sobre ações, as estatísticas que o
  atravessam estão distorcidas; se foi movimento de mercado, estão certas".
  Para `corroborated`, a nota diz que a evidência aponta para evento.
- **"Dentro da janela"** é data ex posterior à primeira observação usada e
  não posterior à última. Um salto exatamente no início não é atravessado.
- **Sem janela fixa no sinal.** `drawdown_from_peak` e o retorno desde o
  início usam a série inteira; um sinal de 252 pregões deixaria passar o
  desdobramento de 2021 que distorce a queda de hoje.
- **O aviso dura até alguém decidir.** Uma reprecificação que se manteve
  fica no aviso, e fora de uma triagem com `unexplained_jump_count=0`, até
  ser rejeitada. É o comportamento pretendido: quem resolve é a pessoa, uma
  vez por salto. A descrição do sinal diz que ele conta saltos **não
  decididos**, não saltos comprovadamente errados.
- **Nada é ajustado por proposta.** A regra da F6 continua intacta.
- O nome do sinal passa por `CheckName`.

### 3.5 Carteira

A posição é derivada dos eventos **confirmados**
(`internal/portfolio/ledger.go`): confirmar um desdobramento multiplica a
quantidade de quem tinha o papel na data ex. É onde um erro de lote pesa
mais.

- `confirm` e `undo-batch`, com `--dry-run` ou não, listam os papéis **em
  carteira** que o lote atinge, por carteira, com a quantidade antes e
  depois.
- Um lote que atinge papel em carteira pede `--touches-portfolio` além do
  escopo. Sem a opção, o comando para depois de listar.
- O aviso do §3.4 chega às respostas de carteira.

### 3.6 Revisão em lote (issue #1)

```
didi events review [TICKER] [--evidence E] [--bdi 02] [--tickers A,B] [--since D]
didi events confirm --corroborated --reason "..." (--bdi B | --tickers A,B) [--since D] [--touches-portfolio] [--dry-run]
didi events confirm 6021,6044,6102 --reason "..." [--type T] [--factor N/D]
didi events reject  --evidence price_move|cash_explained --reason "..." (--bdi B | --tickers A,B | --all) [--dry-run]
didi events reject  6021,6044 --reason "..."
didi events undo-batch LOTE --reason "..." [--dry-run]
```

- `review` só lista, por evidência, com os números gravados, as outras
  classes do emissor e os proventos da mesma data. `--json`, `--csv`.
- **Confirma em lote só `corroborated` e `corroborated_by_sibling`.** Tudo o
  mais, inclusive `typical_ratio`, por lista de ids.
- **Rejeita em lote só `price_move` e `cash_explained`.** Como rejeitado não
  volta, rejeitar `level_held` ou `typical_ratio` em lote apagaria em
  definitivo o aviso de eventos reais de razão atípica; esses, por lista de
  ids.
- **Escopo obrigatório.** A confirmação em lote exige `--bdi` ou
  `--tickers`; **não há `--all` para confirmar nesta fase**: a evidência
  `corroborated` só foi medida nas ações líquidas de lote-padrão, e em
  papéis ilíquidos o teste de volume sobre 10 pregões é ruidoso. A
  rejeição em lote aceita também `--all`. Sem escopo, o comando recusa e
  mostra quantas propostas cada escopo atingiria.
- **Lote tem identidade e volta atrás.** Cada lote ganha um identificador,
  gravado no registro de auditoria de cada evento com o motivo, a evidência
  e os números do momento. `undo-batch` devolve a `proposto` (ou a
  `proposto` a partir de `rejeitado`) **só os eventos que continuam no
  estado em que o lote os deixou**; os que foram editados, cancelados ou
  substituídos depois ficam como estão e são listados.
- `--dry-run` mostra o que seria feito.

MCP e HTTP continuam somente leitura. O assistente vê as propostas por
`get_corporate_events` (status `proposto`, com a evidência) e pelo aviso.

## 4. Fora do escopo

- Confirmação automática, com qualquer evidência.
- Ajustar a série, a posição ou o yield com base em proposta.
- Yield de 12 meses ajustado por eventos confirmados na janela (issue #3).
- **Distinguir cisão, redução de capital e desdobramento.** Uma cisão passa
  pelos mesmos testes de um desdobramento (PCAR3). A revisão mostra a
  evidência; o tipo continua sendo decisão de quem confirma.
- **O extrato da B3 como evidência** (`statement_matched`). As linhas de
  desdobro, grupamento e bonificação do extrato de Movimentação são a única
  fonte externa de evento sobre ações ao alcance da base, e seriam mais
  fortes que qualquer teste de preço e volume, para os papéis que a pessoa
  teve. Fica para depois por dois motivos: o leitor do extrato ainda não foi
  validado contra arquivo real
  ([#7](https://github.com/phbpx/didi/issues/7)), e as linhas de evento do
  extrato hoje são conferidas e descartadas, não guardadas. A correção do
  leitor na tabela do §3.2 entra nesta fase; a evidência nova, não.
- Bonificações pequenas: o limiar de 25 % não enxerga +5 %, +10 % ou +20 %.
- Fonte estruturada para eventos sobre ações (FRE da CVM, avisos aos
  acionistas): continua sendo a solução de fundo, e continua sem estudo.
- Troca de ticker.

## 5. Fatias

| Fatia | Conteúdo |
| --- | --- |
| F13.1 | Detector: rejeitado não volta; uma série por ISIN; sem espera; tolerância única de 4 %; evidência (constantes nomeadas, com a medição ao lado); passada que varre a base e regrava as propostas abertas, com trilha; passada ao fim de `import` e `update`, com `--no-detect`; conciliação do extrato da B3 sem depender do tipo |
| F13.2 | Aviso: `unexplained_jumps` em indicadores, comparação, retorno real, série ajustada e sinais; sinal `unexplained_jump_count`; contexto e resumo da triagem; `warnings` da carteira; lacuna na cobertura; as quatro portas |
| F13.3 | Revisão: `events review`; confirmação e rejeição em lote e por lista; identificador de lote; `undo-batch`; papéis em carteira atingidos; `--dry-run` |
| F13.4 | Guias em `docs/pt` e `docs/en` |

## 6. Aceite

| Cenário | Verificável |
| --- | --- |
| Série sintética com desdobramento de 1:3, quantidade triplicada e volume financeiro igual | `corroborated`; `indicators` traz `unexplained_jumps`; `signals` traz `unexplained_jump_count = 1` |
| Queda de 50 % com volume financeiro 4× o anterior e nível mantido | `typical_ratio`: avisa, com o volume no aviso; não entra em lote |
| Queda de 33 % explicada por provento confirmado na mesma data ex | `cash_explained`: sem aviso; visível em `review` |
| Alta de 30 % que volta em três pregões | `price_move`: sem aviso |
| Alta de 40 % que se mantém, com volume 8× | `level_held`: avisa com texto condicional; só sai por `reject` com id |
| Salto de 19:1 com nível mantido | `level_held`: avisa; só se confirma por id e com `--factor` |
| Desdobramento de 1:4 em ON líquida e PN ilíquida, no mesmo dia | ON `corroborated`; PN `corroborated_by_sibling` |
| ON e PN caindo 50 % no mesmo dia, com volume alto nas duas | Nenhuma é corroborada pela outra |
| Salto com 7 pregões depois | O teste de volume usa os 7; com 4, a evidência não pode ser `corroborated` |
| Desdobramento de 2021 numa série até hoje | `signals` conta; `indicators --from` posterior ao salto não lista; `--from` igual à data ex também não |
| Proposta antiga gravada como `livre` com razão 0,2415 | Depois da passada, gravada como `1:4`, com registro `reclassified` |
| Extrato da B3 com linha de bonificação e proposta gravada como desdobramento de mesmo fator | A conciliação encontra a proposta e informa a diferença de tipo, em vez de "a base não tem evento" |
| Depois de `confirm` | O aviso some; retorno e posição refletem o evento |
| Depois de `reject` | O aviso some e uma nova carga não repropõe |
| Salto só na série fracionária de um ISIN com lote-padrão | Nenhuma proposta |
| Papel que não negocia mais, com salto antigo, numa base que nunca rodou o detector | A primeira carga cria a proposta |
| `confirm --corroborated` sem escopo | Recusa e mostra a contagem por escopo |
| `confirm --corroborated --bdi 02` com papel em carteira entre os atingidos | Lista quantidade antes e depois e para; com `--touches-portfolio`, confirma |
| `confirm --corroborated --all` | Recusa: a confirmação em lote não tem `--all` nesta fase |
| `reject --evidence level_held --all` | Recusa: essa evidência só por lista de ids |
| `confirm` em lote, um evento cancelado à mão, depois `undo-batch` | Os demais voltam a `proposto`; o cancelado fica e é listado |
| Carteira com posição na data ex de um salto em aberto | `positions` e `performance` trazem o aviso para o papel |
| Carteira que vendeu tudo antes da data ex do salto | Nenhum aviso |
| Provento em dinheiro importado que explica um salto já proposto | A passada depois da importação regrava a proposta como `cash_explained` e o aviso some, sem carga de cotações |
| ON confirmada sozinha por id, PN ainda proposta | A PN continua `corroborated_by_sibling` |
| ON rejeitada, PN ainda proposta | A PN não é corroborada pela ON |
| Extrato da B3 com linha de desdobro e evento `rejeitado` na mesma data | A conciliação avisa que o extrato contradiz a rejeição |
| `didi import` com cinco arquivos | Uma passada, no fim |
| `didi update` que importa um diário com salto | Proposta criada sem comando extra; `--no-detect` não cria |
| Triagem com `unexplained_jump_count=0` | Papéis com salto não decidido, em qualquer data da série, ficam fora |
| Vocabulário | `CheckName` aceita o sinal; nomes de evidência e de campo sem termo proibido e sem letras de classe |
| Base real | Medidos e registrados no roteiro: tempo de `update` com a passada, de uma triagem fria e de `events coverage` |

## 7. Perguntas em aberto

1. **Os limiares vêm de uma base só.** 15 % para o nível, 0,4 a 2,5 para o
   volume financeiro e 10 % para o provento foram escolhidos olhando 171
   propostas. Ficam como constantes nomeadas, com a medição ao lado.
2. **26 das 44 propostas corroboradas não foram conferidas** contra fonte
   externa. Antes do primeiro lote na base principal, conferir a lista à
   mão; é pequena. Fora das ações líquidas de lote-padrão a evidência não
   foi medida, e por isso a confirmação em lote não tem `--all` (§3.6).
   Abrir o lote a outros universos pede medir antes.
3. **Altas moderadas sem razão típica.** Das 34 `level_held`, cerca de uma
   dúzia são altas de 25 % a 60 % que se mantiveram, quase certamente
   movimento de mercado (um grupamento de razão tão pequena é raro). Tirá-las
   do aviso reduziria o ruído, ao custo de reintroduzir uma faixa de razão
   na regra. Deixei no aviso; a decisão pode esperar o uso.
4. **A revisão das 50 é manual.** No universo líquido são 50 propostas a
   decidir uma a uma, uma única vez. Na base inteira o número é maior e não
   foi medido por evidência fora do universo líquido.

## 8. O que cada ponto das revisões virou

**Primeira rodada**

| Ponto | Resultado |
| --- | --- |
| Classe A não distingue desdobramento de queda real | A corroboração passou a exigir volume financeiro estável e nível mantido, só para razões inteiras (§3.3) |
| Tolerância divergente entre serviço e CLI | Uma tolerância de 4 % (§3.2) |
| Janela de 252 pregões não cobre B3SA3 | O sinal conta a série inteira (§3.4) |
| Números do §2 não fecham | As 9 a mais vinham da série fracionária; tabela refeita por evidência, somando 171 |
| Duas definições de "salto extremo"; faixa de 20 a 50 % | A noção saiu; decide o nível mantido |
| A tabela media uma coisa e a classe usava outra | O §2 conta pela evidência do §3.3 |
| "Mesma companhia", "1 observação depois" | Definidos (§3.3, §3.1) |
| Letras A/B/C podem ser lidas como nota | Nomes descritivos |
| Lote sem desfazer; escopo padrão do lote | Identificador de lote, `undo-batch`, escopo obrigatório (§3.6) |
| Custo da cobertura | Deixou de existir: a evidência é gravada (§3.2) |

**Segunda rodada**

| Ponto | Resultado |
| --- | --- |
| A carteira não aparecia | §3.5: papéis atingidos no lote e no desfazer, opção explícita, aviso nas respostas de carteira |
| Rótulo gravado e rótulo recalculado eram duas verdades | A passada regrava as propostas abertas; tabela de leitores; conciliação do extrato corrigida (§3.2) |
| O aviso inclui movimento de mercado que se mantém | Medido: 17 das 50 com volume disparado, e o volume não separa os casos (§2). O texto do aviso ficou condicional e traz o volume; o aviso dura até a decisão (§3.4) |
| Rejeição em lote de `level_held` | Lote de rejeição só para `price_move` e `cash_explained` (§3.6) |
| `undo-batch` sobre evento alterado depois | Só desfaz os que continuam no estado do lote e lista os demais |
| Borda da janela | Data ex posterior à primeira observação usada |
| Volume com 5 a 9 pregões | Usa os disponíveis, com mínimo de 5 |
| "Mesma razão" entre classes | A mesma razão típica |
| Primeira carga só nos instrumentos da carga | A passada varre a base inteira, sempre |
| Nome duplicado em `signals` | Lista `unexplained_jumps`, sinal `unexplained_jump_count` |
| Tipo recalculado | Tipo e fator gravados pela passada; `--type` e `--factor` na confirmação |
| Extrato da B3 como evidência | Registrado como próxima evidência, fora desta fase, com os motivos (§4) |

**Terceira rodada**

| Ponto | Resultado |
| --- | --- |
| "Sempre em dia" não valia para `cash_explained` nem para `corroborated_by_sibling` | A passada roda também depois de toda escrita em eventos; a outra classe corrobora por proposta `corroborated` ou por evento confirmado; rejeitada não corrobora (§3.2, §3.3) |
| Quais propostas a passada regrava | Só as de `source = detector` (§3.2) |
| Aviso na carteira pegava quem vendeu antes | Critério passou a ser posição na data ex (§3.4) |
| Status em que a conciliação do extrato procura | `confirmado`, `proposto` e `rejeitado`, com mensagem própria para o rejeitado (§3.2) |
| Uma passada por comando | Escrito (§3.2) |
| `--all` fora do universo medido | Saiu da confirmação em lote nesta fase; ficou na rejeição (§3.6, §7) |

## 9. Emendas da implementação (F13.1, 15/11/2026; aceitas em 21/11/2026)

A implementação da F13.1 rodou na cópia de uma base real e mostrou duas
coisas que as medições do §2 não podiam ver. As duas viraram mudança de
regra; ficam aqui porque alteram um documento já aceito.

**Por que as medições não viam.** As 171 propostas do §2 foram contadas com
o detector antigo, que exigia 20 observações depois do salto. Sem essa
espera (§3.1), o universo líquido passou a ter **261** propostas, e as 90 a
mais estão quase todas num único dia.

### 9.1 Evidência nova: `market_wide`

Em 26/10/2026 a base registra uma queda geral: 95 emissores abriram de 25 %
a 50 % abaixo do fechamento anterior. Cada um virou uma proposta, a maioria
com cara de bonificação (+33 %, +50 %), nível mantido e aviso. Pior: **onze
ações líquidas abriram a exatamente metade do fechamento anterior, com
volume financeiro normal** (CSAN3, CYRE3, RENT3, MRVE3, EZTC3, entre
outras), e passavam como `corroborated` de 1:2, prontas para confirmação em
lote.

Um evento sobre ações é de um emissor. Quando muitos emissores sem relação
saltam no mesmo sentido no mesmo dia, é o mercado (ou o dado daquele dia).

| Regra | |
| --- | --- |
| Dia de mercado | 10 ou mais emissores distintos (posições 3 a 6 do ISIN) com proposta aberta no mesmo sentido na mesma data ex |
| O que seria `corroborated` nesse dia | Vira `typical_ratio`: avisa, e **nunca** entra em lote. Num dia assim, preço e volume não corroboram nada |
| O resto (`typical_ratio`, `level_held`, `price_move`) | Vira `market_wide`: não avisa; pode ser rejeitado em lote, como `price_move` |
| `cash_explained` | Não muda |
| Corroboração por outra classe | Não se aplica a propostas de um dia de mercado |

O limiar de 10 vem da mesma base: um dia comum tem de 0 a 3 saltos; o dia
26/10/2026 tem 95 emissores, e os seguintes mais movimentados têm de 16 a
28. Cada proposta guarda quantos emissores saltaram com ela
(`issuers_same_day`).

### 9.2 Nível mantido exige reter metade do salto

O cenário de aceite "alta de 30 % que volta em três pregões é `price_move`"
falhava com a regra dos 15 %: metade de um salto pequeno ainda fica a menos
de 15 % da razão. O nível mantido passou a exigir também que a média dos 5
pregões retenha **pelo menos metade do salto, em logaritmo**. No universo
líquido isso mudou duas propostas (CGAS3 e HETA4, altas de 26 % e 31 % que
ficaram em 7 % e 12 %).

### 9.3 Números depois da implementação

Universo líquido, 261 propostas, com as regras deste documento e das
emendas:

| Evidência | Propostas |
| --- | --- |
| `cash_explained` | 7 |
| `corroborated` | 42 |
| `corroborated_by_sibling` | 3 |
| `typical_ratio` | 27 |
| `level_held` | 32 |
| `market_wide` | 75 |
| `price_move` | 75 |

Na base inteira a passada cria 2.358 propostas em cerca de 3 segundos, e
uma segunda passada não muda nada. Fora do universo líquido há 111
`corroborated`, a maior parte em FIIs e BDRs, onde a evidência **não foi
conferida**: é mais um motivo para a confirmação em lote não ter `--all`.

### 9.4 O que a emenda muda no resto do documento

- §3.3 ganha a evidência `market_wide` e a condição de retenção.
- §3.4: `market_wide` não conta para o aviso.
- §3.6: a rejeição em lote vale para `price_move`, `cash_explained` e
  `market_wide`.
- §7.2: as corroboradas a conferir antes do primeiro lote passam a ser 45.
