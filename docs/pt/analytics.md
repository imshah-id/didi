# Indicadores, benchmarks e retorno real

**Idioma:** Português · [English](../en/analytics.md)

Esta página cobre as estatísticas que o Didi deriva das séries de preço: indicadores de retorno e risco (`didi indicators`), séries de referência do Banco Central (`didi rates`), comparação de um ativo com um benchmark (`didi compare`) e retorno deflacionado pela inflação (`didi real`). É para quem quer saber exatamente o que cada número significa, sobre qual série foi calculado e qual trecho de datas ele cobre.

Tudo aqui é **estatística derivada**: calculada na hora, nunca gravada na base, e sujeita a mudar quando a base ou os eventos mudam (o campo `revision` identifica o estado usado). Nada é recomendação ([ADR-0001](../design/adr/0001-recomendacoes.md)).

## Indicadores: `didi indicators`

```sh
didi indicators PETR4 --from 2023-01-01
didi indicators PETR4 --from 2023-01-01 --source raw
didi indicators PETR4 --from 2023-01-01 --rolling --windows 21,200
didi --json indicators PETR4 --from 2023-01-01
```

### O que é calculado

Sobre os fechamentos da série escolhida, na janela pedida:

| Campo (JSON, em `summary`) | Significado |
| --- | --- |
| `from`, `to`, `observations` | Primeira e última data efetivamente usadas e número de observações. |
| `first_close`, `last_close` | Fechamento inicial e final da série usada. |
| `total_return` | Último fechamento ÷ primeiro − 1. |
| `cagr` | Taxa composta anual de crescimento. |
| `volatility` | Volatilidade anualizada. |
| `max_drawdown`, `max_drawdown_peak`, `max_drawdown_trough` | Maior queda de um pico até um fundo, como fração negativa, com as duas datas. |
| `high`, `high_date`, `low`, `low_date` | Maior e menor fechamento da janela. |
| `best_day`, `best_day_date`, `worst_day`, `worst_day_date` | Maior e menor retorno diário simples. |

No JSON, retornos e taxas são frações (`0.05` é 5%); a saída de texto os mostra como percentual.

### Flags

| Flag | Padrão | Significado |
| --- | --- | --- |
| `--from` | primeira observação | Primeira data, inclusiva. |
| `--to` | última observação | Última data, inclusiva. |
| `--source` | `adjusted` | Série usada: `adjusted` (ajustada por eventos) ou `raw` (preços como negociados). |
| `--mode` | `all` | Modo do ajuste quando a série é ajustada: `all` ou `stock`. |
| `--rolling` | desligado | Imprime as linhas diárias (SMA/EMA, volatilidade móvel, drawdown). |
| `--windows` | `21,50,200` | Janelas das médias móveis, em observações. |
| `--vol-window` | `21` | Janela da volatilidade móvel, em observações. |
| `--bdi` | | Filtro de código BDI (a classificação do papel no boletim diário da B3; `02` é o lote padrão). Obrigatório quando o ticker tem mais de uma série. |
| `--market` | | Filtro de tipo de mercado (`TPMERC`). |

### Qual série

Por padrão, os indicadores usam a **série ajustada**: preços corrigidos para trás pelos eventos corporativos confirmados (veja [Eventos corporativos](events.md)).

- `--mode all` (padrão) aplica eventos de quantidade (desdobramentos, grupamentos, bonificações) **e** proventos em dinheiro, pelo valor bruto. O `total_return` aproxima então um retorno de preço mais proventos antes de imposto e sem reinvestimento. **Não é retorno total líquido.**
- `--mode stock` aplica só os eventos de quantidade. O retorno é o do preço, sem os saltos artificiais de um desdobramento.
- `--source raw` usa os preços como negociados, sem ajuste nenhum. Um desdobramento aparece como uma queda.

Eventos com situação `proposto` não entram no ajuste até serem confirmados.

### Convenções

- **CAGR** usa anos de calendário: o número de dias corridos entre a primeira e a última data, dividido por 365,25.
- **Volatilidade** é o desvio-padrão amostral dos retornos logarítmicos diários, anualizado por √252.
- **Drawdown** é o fechamento dividido pelo maior fechamento visto até aquele dia, menos 1. É sempre zero ou negativo. O `max_drawdown` é o menor valor dessa série na janela.
- **Melhor e pior dia** são retornos diários simples (fechamento ÷ fechamento anterior − 1).
- **Janelas** contam observações (pregões com dado na base), não dias corridos.

### As linhas diárias (`--rolling`)

Com `--rolling`, a resposta inclui uma linha por observação:

| Campo | Significado |
| --- | --- |
| `date`, `close` | Data e fechamento da série usada. |
| `return`, `log_return` | Retorno diário simples e logarítmico. |
| `cumulative_return` | Fechamento ÷ primeiro fechamento − 1. |
| `drawdown` | Queda em relação ao pico corrente. |
| `volatility` | Volatilidade móvel anualizada, na janela `--vol-window`. |
| `averages` | Para cada janela de `--windows`: `sma` (média móvel simples) e `ema` (média móvel exponencial, iniciada na primeira SMA, com fator 2 ÷ (N + 1)). |

Um campo fica ausente enquanto a janela dele não acumulou observações suficientes. `--csv` para indicadores exige `--rolling` (o resumo é um registro só; use `--json`), e as colunas são `date`, `close`, `return`, `log_return`, `cumulative_return`, `drawdown`, `volatility` e um par `sma_N`, `ema_N` por janela.

### `covered`, `clipped` e `events_used`

A resposta declara o que foi de fato usado. Leia estes campos antes do número:

| Campo | Significado |
| --- | --- |
| `source`, `mode` | A série e o modo de ajuste usados. |
| `requested` | A janela que você pediu (`from`, `to`). |
| `covered` | O trecho efetivamente usado: a primeira e a última observação que entraram no cálculo. Se você pede desde 2015 e a base começa em 2021, `covered.from` é de 2021. |
| `clipped`, `clip_reason` | `clipped` é verdadeiro quando, na série ajustada, um trecho mais antigo da janela não pôde ser ajustado. Os indicadores cobrem então só o trecho ajustável mais recente, e `clip_reason` diz quantas observações ficaram de fora e onde o cálculo começa. |
| `unadjustable` | Os trechos que não puderam ser ajustados. |
| `events_used` | Quantos eventos confirmados entraram no ajuste. Com `--source raw`, é zero. |
| `revision` | A revisão da base. |
| `notes` | Os avisos que acompanham toda resposta. |

`clipped` falso não quer dizer que a janela pedida foi atendida por inteiro: compare sempre `requested` com `covered`.

Saída ilustrativa (valores inventados):

```
PETR4/010/02  PETROBRAS · source adjusted (mode all, 14 event(s)) · revision 128
covered       2023-01-02 → 2026-11-13 · 965 observations
price         18.412300 → 38.420000
total return  +108.67%   CAGR +20.98% a.a.
volatility    27.40% a.a. (daily log returns × √252)
max drawdown  -19.85% (2024-02-19 → 2024-06-14)
high / low    41.050000 (2026-08-04) / 17.903100 (2023-03-23)
best / worst  +6.12% (2023-05-16) / -9.31% (2024-03-08)
derived statistics; not net total return — see --json notes
```

O preço inicial tem muitas casas porque é um preço ajustado, não o preço negociado naquele dia.

### Outras portas

| Porta | Como |
| --- | --- |
| MCP | tool `get_indicators` (`codneg`, `tpmerc`, `codbdi`, `from`, `to`, `source`, `mode`, `rolling`, `windows`, `vol_window`) — ver [Servidor MCP](mcp.md) |
| HTTP | `GET /v1/indicators` (`codneg` obrigatório, `tpmerc`, `codbdi`, `from`, `to`, `source`, `mode`, `rolling`, `windows`, `vol_window`) — ver [API HTTP](http-api.md) |
| Go | `Client.Indicators(ctx, didi.IndicatorParams{CodNeg: "PETR4"})` — ver [Pacote Go](go-package.md) |

O raciocínio por trás dessas escolhas está em [PRD-F7](../design/PRD-F7-INTEGRACAO.md).

## Séries de referência: `didi rates`

Para comparar com a renda fixa e descontar a inflação, o Didi guarda três séries do SGS (Sistema Gerenciador de Séries Temporais), a API de dados abertos do Banco Central:

| Série | Código SGS | O que é |
| --- | --- | --- |
| `CDI` | 12 | Taxa CDI diária, em % ao dia. O CDI é a taxa dos empréstimos entre bancos, referência usual da renda fixa. |
| `SELIC` | 11 | Taxa Selic diária, em % ao dia. |
| `IPCA` | 433 | IPCA mensal, em % no mês. É o índice oficial de inflação ao consumidor. |

### `didi rates update`

```sh
didi rates update
didi rates update --series CDI,SELIC,IPCA
```

| Flag | Padrão | Significado |
| --- | --- | --- |
| `--series` | `CDI,IPCA` | Séries a atualizar, separadas por vírgula: `CDI`, `SELIC`, `IPCA`. |

O comando acessa a rede. Na primeira vez, busca cada série desde 01/01/2021; depois, a partir do último ponto guardado, com uma semana de sobreposição. Reimportar é inofensivo: pontos iguais contam como `unchanged`, e uma resposta idêntica a uma já importada sai como `noop`. Se o Banco Central publicar um valor diferente para uma data já guardada, o valor existente é mantido e a divergência é contada em `conflicts`.

A `SELIC` não está no padrão: para usá-la como benchmark, peça-a em `--series`.

`didi update --rates` faz a mesma atualização de `CDI` e `IPCA` junto com a rotina de atualização das cotações.

Saída ilustrativa:

```
completed CDI: 1472 points · 1472 added · 0 unchanged · 0 conflicts · 2021-01-04 → 2026-11-13 · revision 129
completed IPCA: 70 points · 70 added · 0 unchanged · 0 conflicts · 2021-01-01 → 2026-10-01 · revision 130
```

### `didi rates coverage`

```sh
didi rates coverage
```

Mostra, por série, a primeira e a última data e o número de pontos. Saída ilustrativa:

```
CDI    2021-01-04 → 2026-11-13 · 1472 points
IPCA   2021-01-01 → 2026-10-01 · 70 points
```

O ponto mensal do IPCA é datado no primeiro dia do mês a que se refere. A mesma cobertura aparece em `GET /v1/rates`, no bloco `reference_series` da tool MCP `get_coverage` e em `Client.RatesCoverage(ctx)`.

## Ativo contra benchmark: `didi compare`

```sh
didi compare PETR4 --from 2023-01-01
didi compare PETR4 --benchmark CDI --from 2023-01-01
didi compare ITUB4 --benchmark SMAL11 --from 2024-01-01 --to 2025-12-31
```

| Flag | Padrão | Significado |
| --- | --- | --- |
| `--benchmark` | `BOVA11` | `CDI`, `SELIC` ou um ticker da base (`BOVA11` ≈ Ibovespa, `SMAL11`, `IVVB11`). |
| `--from` | | Primeira data, inclusiva. |
| `--to` | | Última data, inclusiva. |
| `--source` | `adjusted` | Perna do ativo: `adjusted` ou `raw`. |
| `--bdi` | | Filtro de BDI do ativo. |
| `--market` | | Filtro de tipo de mercado do ativo. |

### Datas comuns

As duas pernas são alinhadas **apenas nas datas em que ambas têm valor**; nada é interpolado. `observations` é o número de datas comuns, e `from`/`to` são a janela efetiva, que pode ser mais curta que a pedida. As estatísticas das duas pernas são calculadas sobre esse mesmo conjunto de datas. Com menos de duas datas comuns, o comando devolve erro.

### Os benchmarks

**CDI e SELIC** entram como um **índice acumulado** das taxas diárias do Banco Central: o índice de cada dia é o produto de (1 + taxa ÷ 100) de todos os dias da janela até ele. É uma taxa bruta, sem imposto. Se a série não está na base, o comando pede `didi rates update`.

**Índices de mercado** entram por **ETFs da própria base, declarados como proxies**. O Didi não busca a série oficial do índice; usa o fundo que o replica, sempre pela série ajustada dele:

| Ticker | Representa |
| --- | --- |
| `BOVA11` (padrão) | Ibovespa |
| `SMAL11` | Índice Small Cap |
| `IVVB11` | S&P 500 em reais |
| `DIVO11` | Índice Dividendos |

Um ETF difere do índice oficial pelas taxas do fundo, pelo reinvestimento interno de dividendos e pelo erro de aderência. A resposta diz isso no campo `benchmark.describes`, e a saída de texto o repete na linha `benchmark:`.

Qualquer outro ticker da base também serve como benchmark (um ativo contra outro); nesse caso não há `describes`. O ETF precisa estar na base no período, é claro.

### As estatísticas

| Campo | Significado |
| --- | --- |
| `asset`, `benchmark` | Cada perna: `name`, `kind` (`instrument` ou `rate_index`), `source` (`adjusted`, `raw` ou `rates`), `describes`, `events_used` e o `summary` com retorno total, CAGR, volatilidade e drawdown máximo, nas convenções dos indicadores. |
| `excess_return` | Retorno total do ativo menos o do benchmark: uma diferença, em pontos percentuais. |
| `relative_return` | (1 + retorno do ativo) ÷ (1 + retorno do benchmark) − 1: a versão composta. |
| `excess_cagr` | CAGR do ativo menos CAGR do benchmark. |
| `beta` | Covariância dos retornos diários simples das duas pernas ÷ variância dos retornos do benchmark. |
| `correlation` | Correlação de Pearson dos retornos diários simples. |

**Beta e correlação não são calculados contra um índice de taxa.** Um índice de CDI ou Selic quase não varia de um dia para o outro; a variância dele é ruído, e beta e correlação contra ele não significam nada. Nesses casos os dois campos vêm zerados, e `notes` ganha um aviso dizendo isso. Não leia o zero como "sem correlação".

Saída ilustrativa (valores inventados):

```
PETR4 vs CDI · 2023-01-02 → 2026-11-13 · 965 common dates · revision 130
benchmark: CDI accumulated from Banco Central daily rates
              PETR4 (adjusted)  CDI (rates)
total return  +108.67%          +52.31%
CAGR          +20.98%           +11.50%
volatility    27.40%            0.07%
max drawdown  -19.85%           0.00%
excess return +56.36 pp · relative +37.00% · excess CAGR +9.48 pp · beta 0.00 · correlation 0.00
aligned on common dates; facts, not recommendations (ADR-0001)
```

### Outras portas

| Porta | Como |
| --- | --- |
| MCP | tool `compare_with_benchmark` (`codneg`, `tpmerc`, `codbdi`, `benchmark`, `from`, `to`, `source`) — ver [Servidor MCP](mcp.md) |
| HTTP | `GET /v1/compare` (`codneg` obrigatório, `tpmerc`, `codbdi`, `benchmark`, `from`, `to`, `source`) — ver [API HTTP](http-api.md) |
| Go | `Client.Compare(ctx, didi.CompareParams{CodNeg: "PETR4", Benchmark: "CDI"})` — ver [Pacote Go](go-package.md) |

A comparação da carteira com um benchmark usa as mesmas convenções; veja [Carteira](portfolio.md).

## Retorno real: `didi real`

```sh
didi real PETR4 --from 2023-01-01
didi real PETR4 --from 2023-01-01 --to 2025-12-31 --source raw
```

| Flag | Padrão | Significado |
| --- | --- | --- |
| `--from` | | Primeira data, inclusiva. |
| `--to` | | Última data, inclusiva. |
| `--source` | `adjusted` | Perna nominal: `adjusted` ou `raw`. |
| `--series` | `IPCA` | Série deflatora. O IPCA é a série de inflação disponível. |
| `--bdi` | | Filtro de BDI. |
| `--market` | | Filtro de tipo de mercado. |

### A conta

```
real = (1 + nominal) ÷ (1 + inflação acumulada) − 1
```

A perna nominal é o retorno total da série ajustada (modo `all`), a menos que você peça `--source raw`. Os números são brutos: sem imposto e sem reinvestimento. O CAGR real usa a mesma convenção de anos de calendário.

### Meses inteiros

O IPCA é mensal, e o Didi **não interpola dentro do mês**. A inflação é acumulada sobre meses inteiros: **do mês seguinte ao de `from` até o mês de `to`**, inclusive.

- Janela de 15/01/2024 a 20/06/2024: acumula fevereiro, março, abril, maio e junho de 2024 (5 meses). Janeiro não entra; junho entra inteiro.
- Janela dentro de um único mês: inflação zero.

As datas `from` e `to` usadas nessa regra são as efetivas, isto é, a primeira e a última observação do papel na janela pedida.

### Como a janela é recortada

O IPCA de um mês só é publicado no mês seguinte. Quando `to` cai em um mês ainda não publicado na base, a janela **inteira** é recortada, não só a inflação:

1. `to` passa a ser o último dia do último mês publicado (na prática, a última observação do ativo até esse dia).
2. O retorno nominal é recalculado até essa data.
3. A resposta vem com `clipped` verdadeiro e `clip_reason` dizendo de onde para onde a janela foi recortada.

Assim, nominal e inflação cobrem sempre o mesmo período. O comando devolve erro se o IPCA não está na base (rode `didi rates update`), se a série tem meses faltando dentro da janela ou se o último mês publicado é anterior ao início da janela.

### A resposta

| Campo | Significado |
| --- | --- |
| `from`, `to` | A janela nominal efetiva, já recortada. |
| `source` | A série da perna nominal. |
| `nominal` | `total_return` e `cagr` nominais. |
| `inflation` | `series`, `from_month` e `to_month` (primeiro e último mês acumulados), `months`, `accumulated` (inflação acumulada, fração) e `last_published` (último mês na base). |
| `real_total_return`, `real_cagr` | O retorno real e sua taxa anual. |
| `clipped`, `clip_reason` | Se e por que a janela foi recortada. |
| `revision`, `notes` | A revisão da base e os avisos. |

Saída ilustrativa (valores inventados), com a janela recortada:

```
PETR4  PETROBRAS · source adjusted · 2023-01-02 → 2026-10-30 · revision 130
CLIPPED: IPCA published through 2026-10; nominal window clipped from 2026-11-13 to 2026-10-30
nominal       +104.10%  (CAGR +20.49% a.a.)
inflation     +17.85%  IPCA, 45 whole month(s) 2023-02 → 2026-10 (published through 2026-10)
real          +73.19%  (CAGR +15.43% a.a.)
real = (1+nominal)/(1+inflation) − 1; gross, no tax, no reinvestment; not a recommendation (ADR-0001)
```

Ao citar o resultado, cite junto a janela efetiva, o número de meses e o recorte.

### Outras portas

| Porta | Como |
| --- | --- |
| MCP | tool `get_real_return` (`codneg`, `tpmerc`, `codbdi`, `from`, `to`, `source`) — ver [Servidor MCP](mcp.md) |
| HTTP | `GET /v1/real` (`codneg` obrigatório, `tpmerc`, `codbdi`, `from`, `to`, `source`) — ver [API HTTP](http-api.md) |
| Go | `Client.RealReturn(ctx, didi.RealParams{CodNeg: "PETR4"})` — ver [Pacote Go](go-package.md) |

As decisões sobre benchmarks e retorno real estão em [PRD-F9](../design/PRD-F9-BENCHMARK.md).

## Veja também

- [Sinais e triagem](signals-and-screening.md)
- [Eventos corporativos](events.md)
- [Carteira](portfolio.md)
- [Fontes de dados](data-sources.md)
- [Servidor MCP para assistentes](mcp.md)
