# Sinais e triagem

**Idioma:** Português · [English](../en/signals-and-screening.md)

Esta página descreve os sinais do Didi (afirmações factuais e datadas sobre um papel) e a triagem, que percorre a base e devolve os instrumentos que satisfazem critérios escolhidos por você. É para quem usa `didi signals` e `didi screen` na linha de comando e para quem consome as mesmas respostas por MCP, HTTP ou pelo pacote Go. Nenhum dos dois recursos recomenda, seleciona ou ordena por mérito; a página explica também como essa fronteira é mantida.

## Parte 1: sinais

### O que é um sinal

Um sinal é uma afirmação factual e datada sobre a série de preços ou sobre os eventos de um instrumento, por exemplo "o último fechamento está 12% abaixo da média de 200 observações". Não é um juízo. Cada sinal traz:

| Campo | Significado |
| --- | --- |
| `name` | Nome do sinal; descreve a condição. |
| `value` | O número. |
| `unit` | Unidade: `ratio` (fração), `ratio_annualized` (fração anualizada), `brl` (reais), `days`, `count` ou `boolean` (0 ou 1). |
| `as_of` | Data a que o fato se refere. |
| `window` | Janela usada no cálculo, quando há. |
| `source` | De onde veio: `adjusted` (série ajustada por eventos), `raw` (preços como negociados), `events` (eventos confirmados) ou `calendar`. |
| `detail` | Dados de apoio (datas de máxima e mínima, média, contagem, pagamentos), quando há. |

**Unidades importam.** Razões são frações: um retorno ou um yield de 5% vale `0.05` no JSON, no CSV e nos critérios da triagem. A saída de texto da CLI mostra as razões como percentual só para leitura.

Sinais são calculados na hora, nunca gravados, e mudam quando a base ou os eventos mudam (campo `revision`).

### Como consultar

```sh
didi signals PETR4
didi signals PETR4 --bdi 02
didi --json signals PETR4
didi --csv signals PETR4
```

| Flag | Significado |
| --- | --- |
| `--bdi` | Filtro de código BDI (a classificação do papel no boletim diário da B3; `02` é o lote padrão). Obrigatório quando o ticker tem mais de uma série. |
| `--market` | Filtro de tipo de mercado (`TPMERC`). |

As mesmas respostas saem por outras portas:

| Porta | Como |
| --- | --- |
| MCP | tool `get_signals` (`codneg`, `tpmerc`, `codbdi`, `today`) — ver [Servidor MCP](mcp.md) |
| HTTP | `GET /v1/signals` (`codneg` obrigatório, `tpmerc`, `codbdi`, `today`) — ver [API HTTP](http-api.md) |
| Go | `Client.Signals(ctx, didi.SignalsParams{...})` — ver [Pacote Go](go-package.md) |

`today` é a data de referência para "dias desde" e "próximos pagamentos"; o padrão é a data de hoje.

Saída ilustrativa de `didi signals` (os valores são inventados):

```
PETR4/010/02  PETROBRAS · as of 2026-11-13 (today 2026-11-15) · revision 128
SIGNAL                       VALUE         WINDOW                                SOURCE    DETAIL
last_close                   R$ 38.4200                                          raw
days_since_last_observation  0 days                                              calendar  last_observation=2026-11-13
median_volume_21d            R$ 912345678.0000  21 observations                  raw
distance_from_52w_high       -6.10%        252 observations                      raw       high_date=2026-08-04
distance_from_52w_low        +21.35%       252 observations                      raw       low_date=2026-01-12
at_52w_high                  no            252 observations                      raw
at_52w_low                   no            252 observations                      raw
return_21d                   +2.48%        21 observations                       adjusted  from=2026-10-14
...
trailing_yield_12m           +9.87%        com dates in (2025-11-13, 2026-11-13]  events
last_distribution            R$ 0.9432                                           events    com_date=2026-08-21 payment_date=2026-11-20
upcoming_payments            1 count                                             events
facts, not recommendations (ADR-0001)
```

O CSV traz as colunas `name`, `value`, `unit`, `as_of`, `window` e `source`.

### Lista de sinais

"Observações" são pregões com dado na base para o instrumento, não dias corridos. A série ajustada é a do modo `all` (eventos de quantidade e proventos em dinheiro); veja [Eventos corporativos](events.md).

**Preço e liquidez (preços como negociados)**

| Sinal | Significado | Unidade | Série |
| --- | --- | --- | --- |
| `last_close` | Último fechamento na base. O `detail` traz `fatcot` (o fator de cotação: o preço vale para um lote desse tamanho) e `per_unit` (fechamento dividido pelo fator). | `brl` | bruta |
| `days_since_last_observation` | Dias úteis (segunda a sexta) entre a última observação e `today`. | `days` | calendário |
| `median_volume_21d` | Mediana do volume financeiro diário das últimas 21 observações: quanto dinheiro mudou de mãos em um dia típico. A mediana ignora o negócio em bloco isolado. | `brl` | bruta |
| `distance_from_52w_high` | Último fechamento ÷ maior fechamento das últimas 252 observações − 1. Zero ou negativo. | `ratio` | bruta |
| `distance_from_52w_low` | Último fechamento ÷ menor fechamento das últimas 252 observações − 1. Zero ou positivo. | `ratio` | bruta |
| `at_52w_high` | 1 se a máxima da janela ocorreu na última observação; senão 0. | `boolean` | bruta |
| `at_52w_low` | 1 se a mínima da janela ocorreu na última observação; senão 0. | `boolean` | bruta |

**Retorno, médias e risco (série ajustada)**

| Sinal | Significado | Unidade | Série |
| --- | --- | --- | --- |
| `return_21d`, `return_63d`, `return_126d`, `return_252d` | Fechamento ajustado atual ÷ fechamento ajustado de N observações atrás − 1. | `ratio` | ajustada |
| `return_ytd` | Retorno no ano: contra o último fechamento ajustado do ano anterior. | `ratio` | ajustada |
| `distance_from_sma_21`, `distance_from_sma_50`, `distance_from_sma_200` | Fechamento ajustado ÷ média móvel simples de N observações − 1. | `ratio` | ajustada |
| `realized_volatility_21d`, `realized_volatility_63d` | Desvio-padrão amostral dos últimos N retornos logarítmicos diários, anualizado por √252. | `ratio_annualized` | ajustada |
| `drawdown_from_peak` | Queda do fechamento ajustado atual em relação ao maior fechamento ajustado da série disponível. Zero ou negativo. O `detail` traz o pico, sua data e as observações desde então. | `ratio` | ajustada |

**Proventos (eventos confirmados)**

| Sinal | Significado | Unidade | Série |
| --- | --- | --- | --- |
| `trailing_distributions_12m` | Soma dos proventos em dinheiro, brutos por unidade, com data-com nos 365 dias até a última observação. Data-com é o último dia em que quem detém o papel tem direito ao provento. | `brl` | eventos |
| `distributions_count_12m` | Quantos proventos entraram nessa soma. | `count` | eventos |
| `trailing_yield_12m` | `trailing_distributions_12m` ÷ último fechamento bruto por unidade. Antes de imposto, sem reinvestimento. | `ratio` | eventos e bruta |
| `last_distribution` | Valor bruto por unidade do provento de data-com mais recente; `as_of` é essa data-com e o `detail` traz tipo, data-ex e data de pagamento. | `brl` | eventos |
| `upcoming_payments` | Quantos proventos confirmados têm data de pagamento depois de `today`; o `detail` lista cada um. | `count` | eventos |

Só entram eventos com situação `confirmado` e valor informado. JCP (juros sobre capital próprio) entra pelo valor bruto, como os dividendos.

### A lista `unavailable`

Um sinal que não pôde ser calculado não vira zero: sai da lista `signals` e aparece em `unavailable`, com `name` e `reason`. Exemplos de motivos:

- `return_252d`: faltam observações anteriores (o motivo diz quantas existem).
- `distance_from_sma_200`, `realized_volatility_63d`, `median_volume_21d`: a janela ainda não se completou.
- `return_ytd`: não há observação do ano anterior na base.
- `trailing_distributions_12m`, `distributions_count_12m`, `trailing_yield_12m`, `last_distribution`: não há proventos em dinheiro confirmados para o ISIN (o identificador internacional do papel), ou o instrumento não tem ISIN.

Duas entradas de `unavailable` não são sinais, e sim avisos sobre a janela: `52w_window_complete` (a base tem menos de 252 observações, e os sinais de 52 semanas usam todas as que existem) e `adjusted_history_complete` (um trecho mais antigo não pôde ser ajustado, e os sinais da série ajustada cobrem só o trecho ajustável mais recente).

Para FIIs, BDRs e ETFs não há fonte automática de proventos. Sem importação manual (`didi events import-csv`), os sinais de proventos desses papéis ficam em `unavailable`; isso quer dizer "não importado", não "não pagou".

### A regra de vocabulário

O Didi não emite recomendação em nenhuma porta ([ADR-0001](../design/adr/0001-recomendacoes.md)). Para os sinais, isso vira regra de nomenclatura: **o nome descreve a condição, nunca a ação**. `drawdown_from_peak` e `distance_from_sma_200` dizem o que é; não existe sinal chamado "compra" ou "sobrevendido".

A regra é verificada pelo código. A função `CheckName` do pacote de sinais rejeita qualquer nome que contenha um destes termos, e todo sinal passa por ela antes de ser emitido:

`buy`, `sell`, `hold`, `bullish`, `bearish`, `oversold`, `overbought`, `strong`, `weak`, `score`, `rating`, `strength`, `recommend`, `target`, `top`, `best`, `worst`, `rank`, `pick`, `winner`

Os seis últimos foram acrescentados com a triagem, para vedar também o vocabulário de ordenação por mérito. Pela mesma decisão, não existe agregação: nenhum "score" ou nota combina sinais. Combinar é juízo, e juízo fica com você. O raciocínio está em [PRD-F8](../design/PRD-F8-SINAIS.md).

## Parte 2: triagem

### A pergunta que ela responde

"Quais instrumentos da base estão nesta condição?" A triagem aplica os **seus** critérios aos sinais de cada instrumento de um universo declarado e devolve os que satisfazem todos, com os valores, mais a conta de quantos não puderam ser avaliados.

Ela existe porque, sem ela, quem quer partir da base inteira acaba escolhendo de memória quais tickers consultar, e o universo vira um juízo implícito e não declarado.

### As regras que impedem um ranking

A triagem segue a regra 2-A do [ADR-0001](../design/adr/0001-recomendacoes.md) (Emenda 1). Os limites são aplicados pelo código e valem em todas as portas:

1. **Um sinal contra um limiar por critério.** Cada critério compara um sinal com um número informado por você, com `>=`, `<=`, `>`, `<` ou `=`.
2. **Só E.** Vários critérios são unidos por conjunção. Não há OU, não há expressão aritmética entre sinais, não há pesos nem contagem de "critérios atendidos".
3. **No máximo um sinal de ordenação, com direção explícita.** `--order SINAL:asc` ou `SINAL:desc`. Pedir dois sinais ou omitir a direção é erro.
4. **Ordem alfabética por padrão.** Sem `--order`, as linhas saem por ticker. A ordem pedida é a ordem daquele fato, não de mérito.
5. **Nenhum critério pronto.** A base não guarda limiares, listas nem combinações. Os números vêm de você.
6. **Universo declarado e ausência contada.** A resposta diz o que foi examinado e quantos instrumentos ficaram sem avaliação, com o motivo.

Um critério fora dessas regras é recusado com uma mensagem que cita a regra.

### Sinais aceitos

A triagem aceita os sinais **escalares**, aqueles cujo valor é um número que se sustenta sozinho:

`last_close`, `days_since_last_observation`, `median_volume_21d`, `distance_from_52w_high`, `distance_from_52w_low`, `at_52w_high`, `at_52w_low`, `return_21d`, `return_63d`, `return_126d`, `return_252d`, `return_ytd`, `distance_from_sma_21`, `distance_from_sma_50`, `distance_from_sma_200`, `realized_volatility_21d`, `realized_volatility_63d`, `drawdown_from_peak`, `trailing_distributions_12m`, `distributions_count_12m`, `trailing_yield_12m`

Ficam de fora `last_distribution` e `upcoming_payments`: são sinais estruturados, cujo significado está no `detail`, e não podem ser comparados com um limiar. Para eles, use `didi signals`.

Ao escrever um limiar, lembre das unidades: razões são frações (`0.05` para 5%; uma queda de 20% é `-0.2`), `median_volume_21d` e preços estão em reais, e `at_52w_high`/`at_52w_low` valem 0 ou 1.

### Comando e flags

```sh
didi screen [--where 'SINAL OP NÚMERO']... [--order SINAL:asc|desc] [--limit N] [--cursor C]
            [--bdi 02] [--tickers A,B,C] [--max-stale-days 5]
```

| Flag | Padrão | Significado |
| --- | --- | --- |
| `--where` | nenhum | Critério `'SINAL OP NÚMERO'`. Pode ser repetida; os critérios são unidos por E. Sem nenhuma, o universo inteiro é listado. |
| `--order` | alfabética por ticker | Ordena por um sinal com direção explícita: `SINAL:asc` ou `SINAL:desc`. |
| `--limit` | 25 | Linhas por página (máximo 100). |
| `--cursor` | | Continua a partir de uma página anterior. |
| `--bdi` | `02` | BDI do universo; qualquer BDI quando `--tickers` é informado. |
| `--market` | `010` | Tipo de mercado do universo (à vista). |
| `--tickers` | | Restringe o universo a estes tickers, separados por vírgula. |
| `--max-stale-days` | 5 | Descarta instrumentos cuja última observação está mais de N dias úteis antes do último pregão da base. |

As outras portas:

| Porta | Como |
| --- | --- |
| MCP | tool `screen_signals` (`criteria`, `order_by` + `direction`, `codbdi`, `tpmerc`, `tickers`, `max_stale_days`, `limit`, `cursor`, `today`) — ver [Servidor MCP](mcp.md) |
| HTTP | `GET /v1/screen` (`where` repetível, `order=SINAL:asc\|desc`, `codbdi`, `tpmerc`, `tickers`, `max_stale_days`, `limit`, `cursor`, `today`) — ver [API HTTP](http-api.md) |
| Go | `Client.Screen(ctx, didi.ScreenParams{...})`, com `didi.ParseScreenCriterion` e `didi.ParseScreenOrder` para ler os textos — ver [Pacote Go](go-package.md) |

### O universo

Por padrão, a triagem examina o **mercado à vista, lote padrão (BDI `02`)**, e só os instrumentos cuja última observação está a no máximo 5 dias úteis do último pregão da base.

A defasagem é medida contra o **último pregão da base** para aquele mercado (`reference_date`), não contra a data de hoje. Uma base atualizada pela última vez há um mês continua tendo universo; o que sai são os papéis que pararam de negociar antes dela.

Para mudar o universo:

- `--bdi 12` examina os fundos imobiliários; os proventos deles só existem na base se você os importou.
- `--tickers A,B,C` restringe a uma lista sua. Nesse caso, o filtro de BDI deixa de valer, a menos que você passe `--bdi`. Tickers que não estão na base voltam em `unknown_tickers`.
- `--max-stale-days N` alarga ou estreita a tolerância de defasagem; `0` mantém só quem negociou no último pregão da base.

### O resultado

Com `--json` (e nas outras portas), a resposta tem estes campos:

| Campo | Significado |
| --- | --- |
| `revision`, `today` | Revisão da base e data de referência. |
| `summary` | Uma frase, feita para ser repetida, com o universo, quantos satisfazem e quantos não foram avaliados e por quê. |
| `universe` | O que foi examinado: `tpmerc`, `codbdi`, `tickers`, `max_stale_days`, `reference_date`, `size` (instrumentos examinados), `excluded_stale` (atendiam ao filtro mas pararam de negociar) e `unknown_tickers`. |
| `criteria` | Os critérios aplicados, como foram entendidos. |
| `ordered_by` | O sinal e a direção da ordenação; `null` significa alfabética por ticker. |
| `columns` | Os sinais presentes nas linhas, na ordem de exibição. |
| `matched` | Quantos instrumentos satisfazem os critérios, antes da paginação. |
| `not_evaluated` | Lista de `reason`, `count` e `example` (um instrumento e o motivo específico dele). |
| `rows` | Um item por instrumento: `codneg`, `codbdi`, `isin`, `name`, `especi`, `as_of` (última observação daquele instrumento) e `signals` (por sinal: `value`, `unit`, `window`). |
| `next_cursor` | Presente quando há mais páginas. |
| `notes` | Os avisos que acompanham toda resposta. |

As colunas são os sinais que você citou nos critérios e na ordenação, seguidos de três colunas de contexto fixas: `last_close`, `median_volume_21d` e `distributions_count_12m`. Elas existem para que um número isolado, como um yield, nunca seja lido sozinho.

### "Não avaliado" não é aprovado nem reprovado

Um instrumento entra em `not_evaluated` quando um sinal usado em um critério ou na ordenação não existe para ele: o papel tem menos de 252 observações e você filtrou por `return_252d`, ou não tem proventos confirmados na base e você filtrou por `trailing_yield_12m`.

Esse instrumento **não satisfez nem falhou**. Tratá-lo como reprovado seria ler ausência como zero: um papel sem eventos na base não tem "yield zero", tem yield desconhecido. Por isso ele é contado à parte, com o motivo, e o `summary` repete a conta. Ao usar o resultado, olhe sempre esse número: se ele for grande, a lista de linhas diz pouco sobre o universo.

As colunas de contexto não tiram ninguém da avaliação. Um instrumento que satisfaz os seus critérios mas não tem um sinal de contexto aparece na lista com a célula vazia (`—` no texto, vazio no CSV).

### Paginação

Quando há mais linhas do que `--limit`, a saída traz `next_cursor` (no texto, uma linha `more: --cursor ...`). Repita o comando com **os mesmos argumentos** mais `--cursor`. O cursor vale para a mesma revisão da base, o mesmo dia e os mesmos critérios, ordenação e universo; se algo disso mudou, o comando devolve erro e a leitura recomeça da primeira página.

`matched`, `not_evaluated` e `summary` referem-se ao resultado inteiro, não à página.

### Saída em CSV

```sh
didi --csv screen --where 'median_volume_21d>=1000000' > triagem.csv
didi --csv --locale br screen --where 'median_volume_21d>=1000000' > triagem.csv
```

O CSV tem as colunas `codneg`, `codbdi`, `isin`, `name`, `as_of` e uma coluna por sinal de `columns`. Os valores são os números crus (frações, não percentuais), e um sinal ausente é uma célula vazia. `--locale br` usa ponto e vírgula e vírgula decimal, para planilhas em português. O CSV traz só as linhas da página: o universo e os não avaliados estão na saída de texto e no JSON. Pela API HTTP, use `format=csv`.

### Um exemplo completo

Suponha que o **seu** critério seja: papéis do lote padrão com volume financeiro mediano de pelo menos R$ 1 milhão por dia e yield dos últimos 12 meses de pelo menos 6%. Os números são um exemplo de critério escolhido por quem pergunta; o Didi não sugere nenhum.

```sh
didi screen --where 'trailing_yield_12m>=0.06' --where 'median_volume_21d>=1000000'
```

Saída ilustrativa (tickers e valores inventados):

```
universe: market 010, bdi 02, last observation within 5 weekdays of 2026-11-13 — 412 instruments (87 stale left out) · today 2026-11-15 · revision 128
criteria: trailing_yield_12m>=0.06 AND median_volume_21d>=1000000 · ordered by: ticker (alphabetical) · matched 3
TICKER  BDI  NAME       AS OF       trailing_yield_12m  median_volume_21d  last_close  distributions_count_12m
AAAA3   02   EMPRESA A  2026-11-13  +7.12%              5234567.00         21.40       4
BBBB4   02   EMPRESA B  2026-11-13  +11.80%             18400210.50        9.87        1
CCCC11  02   EMPRESA C  2026-11-12  +6.03%              1250000.00         34.15       12
not evaluated (neither satisfy nor fail the criteria):
  3 — median_volume_21d unavailable (e.g. DDDD3: needs 21 observations, have 9)
  118 — trailing_yield_12m unavailable (e.g. EEEE3: no confirmed cash distributions for ISIN BREEEEACNOR0)
your criteria over dated facts; not a selection and not a recommendation (ADR-0001)
```

Como ler:

- **Primeira linha: o universo.** Foram examinados 412 instrumentos do mercado à vista, BDI `02`, com observação a até 5 dias úteis de 13/11/2026, o último pregão da base. Outros 87 atendiam ao filtro mas tinham parado de negociar e ficaram de fora.
- **Segunda linha: os critérios como entendidos**, a ordem (alfabética, porque não houve `--order`) e quantos satisfazem: 3.
- **As linhas.** Cada uma tem a data da última observação daquele papel (`AS OF`); `CCCC11` está um pregão atrás dos demais. As colunas de contexto ajudam a ler o yield: `BBBB4` tem o maior percentual, mas ele vem de uma única distribuição em 12 meses (`distributions_count_12m` = 1), o que é diferente de doze pagamentos mensais.
- **Não avaliados.** 121 instrumentos ficaram sem avaliação, 118 deles por não terem proventos confirmados na base. Eles não são "papéis com yield abaixo de 6%": a base simplesmente não sabe. Com 121 de 412 fora da conta, a frase correta é "3 dos 291 avaliados satisfazem", não "3 de 412".
- **Última linha.** O resultado é o conjunto que satisfaz os seus critérios. Não é seleção nem recomendação.

Para ver as mesmas linhas pelo yield, peça a ordenação com direção explícita: `--order trailing_yield_12m:desc`. Essa é a ordem daquele fato, e nada mais.

### Os limites que a própria ferramenta declara

Toda resposta leva em `notes` os avisos abaixo, e a tool MCP os repete ao assistente:

- **Sem classificação setorial.** A base não tem setor nem indústria; diversificação setorial não pode ser verificada aqui.
- **Sem fundamentos.** Não há lucro, payout nem dívida; a sustentabilidade de um provento não pode ser verificada aqui.
- **Um yield passado é um fato sobre o passado.** `trailing_yield_12m` descreve os últimos 365 dias no último fechamento. Ele sobe quando o preço cai e com distribuições extraordinárias, e não diz nada sobre pagamentos futuros. Leia-o junto com `distributions_count_12m`.
- **Sinais de proventos refletem só eventos confirmados na base.** Para empresas, documentos da CVM desde outubro de 2022; para FIIs, BDRs e ETFs, apenas o que você importou com `didi events import-csv`.
- **Cada valor é um fato datado** (veja `as_of` por linha), e a ordem, quando pedida, é a daquele sinal.

Se a cobertura de eventos indicar atos reapresentados ainda não resolvidos (`unsettled_refiled_acts` em `didi events coverage` e no bloco `events` de `get_coverage`), o mesmo provento pode estar contado duas vezes; confira os eventos dos papéis que você mantiver antes de confiar no yield. Veja [Eventos corporativos](events.md).

O desenho e as decisões da triagem estão em [PRD-F12](../design/PRD-F12-TRIAGEM.md).

## Veja também

- [Indicadores, benchmarks e retorno real](analytics.md)
- [Eventos corporativos](events.md)
- [Servidor MCP para assistentes](mcp.md)
- [Conceitos](concepts.md)
- [ADR-0001: sem recomendações e regra 2-A](../design/adr/0001-recomendacoes.md)
