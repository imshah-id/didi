# API HTTP

**Idioma:** Português · [English](../en/http-api.md)

O `didi serve` expõe a base local como uma API JSON somente leitura: as mesmas consultas da linha de comando e do servidor MCP, para programas em outro processo ou em outra linguagem. Esta página descreve como subir o servidor, as convenções de resposta e de erro e cada rota com seus parâmetros. Quem programa em Go e quer usar a base no mesmo processo deve ver [Pacote Go](go-package.md).

## Como iniciar

```sh
didi serve
```

O servidor escuta em `http://127.0.0.1:8777/v1` até ser interrompido (Ctrl+C). Ele lê o diretório de dados indicado por `--data`, por `$DIDI_HOME` ou, na falta dos dois, `~/.didi`.

| Flag | Padrão | Significado |
|---|---|---|
| `--addr` | `127.0.0.1:8777` | Endereço de escuta. |
| `--allow-remote` | desligado | Permite um endereço que não seja de loopback. |
| `--no-portfolio` | desligado | Não registra as rotas da carteira. |

Três coisas a saber antes de expor a API:

- **Somente loopback por padrão.** Sem `--allow-remote`, o servidor recusa iniciar em qualquer endereço que não seja `localhost` ou um IP de loopback.
- **Sem autenticação.** Quem alcança o endereço lê tudo o que a API serve.
- **A carteira é dado pessoal.** As rotas `/v1/portfolio/...` e `/v1/portfolios` vêm ligadas por padrão. Com `--allow-remote`, o servidor avisa que posições, movimentos e resultados ficam acessíveis; use `--no-portfolio` para servir só dados de mercado ([ADR-0002](../design/adr/0002-carteira-custo-caixa-imposto.md)).

A API não tem rotas de escrita. Importações, confirmação de eventos e registro de movimentos são feitos pela [linha de comando](cli.md).

## Convenções

### Requisições

- Todas as rotas são `GET` e recebem parâmetros na query string.
- Datas são `YYYY-MM-DD` (`AAAAMMDD` também é aceito).
- Parâmetros booleanos valem verdadeiro com `1`, `true` ou `yes`; qualquer outro valor é falso.
- Parâmetros de lista aceitam valores separados por vírgula ou o parâmetro repetido (`types=dividendo,jcp` ou `types=dividendo&types=jcp`).
- Os filtros de instrumento usam os nomes dos campos do arquivo da B3: `codneg` (ticker), `tpmerc` (tipo de mercado, por exemplo `010` = à vista) e `codbdi` (código BDI, por exemplo `02` = lote padrão). Um ticker pode ter mais de uma série; as rotas analíticas exigem que o filtro identifique uma só.
- Operadores como `>=` precisam de codificação de URL. Com o `curl`, use `-G --data-urlencode`, como nos exemplos de `/v1/screen`.

### Respostas

- O corpo é JSON (`Content-Type: application/json; charset=utf-8`).
- Datas saem como texto `"YYYY-MM-DD"`; uma data não definida sai como `null`.
- Valores em dinheiro (preços, volumes, custos) saem como **texto decimal** com duas casas, por exemplo `"36.50"`, para que nenhum cliente perca precisão. Estatísticas derivadas (retornos, volatilidade, razões) saem como números, em fração: `0.0812` é 8,12%.
- Quase toda resposta traz `revision` (o contador de alterações da base) e `notes`: as ressalvas que acompanham o dado e que devem chegar a quem o lê. As respostas da carteira trazem também `warnings`.

### Cabeçalhos

| Cabeçalho | Quando | Conteúdo |
|---|---|---|
| `X-Didi-Version` | Em todas as rotas de dados (com sucesso ou erro). | Versão do `didi` que está servindo. |
| `X-Didi-Revision` | Nas respostas bem-sucedidas das rotas de dados. | Revisão da base em que a resposta foi calculada. |

A rota de índice `GET /v1` não envia esses cabeçalhos; a versão vem no corpo.

### CSV

As rotas de série aceitam `format=csv` e respondem `text/csv; charset=utf-8`. O parâmetro `locale` escolhe o dialeto: `en` (padrão; vírgula como separador, ponto decimal) ou `br` (ponto e vírgula, vírgula decimal, CRLF — para Excel e Google Planilhas em português).

Rotas com CSV: `/v1/history`, `/v1/adjusted`, `/v1/events`, `/v1/latest`, `/v1/signals`, `/v1/screen`, `/v1/portfolio/positions`, `/v1/portfolio/statement`, `/v1/portfolio/income`, `/v1/portfolio/sales`, `/v1/portfolio/classes` e `/v1/portfolio/performance` com `rolling=true`. Nas demais, `format=csv` devolve `400 bad_request`. O CSV contém só as linhas da série; resumo, notas e cursores ficam no JSON.

```sh
curl 'http://127.0.0.1:8777/v1/history?codneg=PETR4&codbdi=02&from=2025-06-01&format=csv&locale=br'
```

### Paginação

| Rotas | Parâmetro de entrada | Campo da resposta |
|---|---|---|
| `/v1/instruments`, `/v1/history`, `/v1/adjusted`, `/v1/screen` | `cursor` | `next_cursor` |
| `/v1/events` | `after_id` | `next_after_id` |
| `/v1/imports` | `before_id` | `next_before_id` |

Enquanto o campo de continuação vier na resposta, há mais páginas: repita a requisição com os mesmos parâmetros mais o valor recebido. Um `cursor` é opaco e preso à revisão da base: se a base mudar entre duas páginas, a resposta é `409 revision_changed` e a consulta deve recomeçar do início.

### Erros

Um erro vem com o status HTTP correspondente e este corpo:

```json
{"error": "analytics: ticker matches more than one instrument; pass codbdi", "code": "ambiguous_instrument"}
```

`error` é a mensagem para pessoas; `code` é estável e serve para o programa decidir o que fazer.

| Status | `code` | Quando |
|---|---|---|
| 400 | `bad_request` | Parâmetro inválido ou obrigatório ausente (data malformada, critério de triagem inválido, `format=csv` em rota sem CSV). É o código de qualquer erro sem classificação mais específica. |
| 400 | `bad_cursor` | O `cursor` não é válido. |
| 400 | `ambiguous_instrument` | O ticker corresponde a mais de uma série; informe `codbdi`. |
| 404 | `unknown_instrument` | O instrumento não está na base. |
| 404 | `unknown_portfolio` | Não existe carteira com esse nome. |
| 404 | `no_data` | Não há dados para responder: nenhuma observação na janela, carteira sem movimentos ativos, menos de duas datas em comum com o benchmark, série de taxas ou de inflação ausente da base. |
| 409 | `revision_changed` | A base mudou desde que o cursor foi emitido; recomece a consulta. |
| 422 | `unadjustable` | `strict=true` e a série tem trechos que não podem ser ajustados. |

Um caminho que não existe devolve `404` e um método diferente de `GET` devolve `405`, ambos em texto simples, sem o corpo JSON acima. Com `--no-portfolio`, as rotas da carteira não existem e caem no primeiro caso.

## Índice e estado

### `GET /v1`

Descreve o próprio serviço. Sem parâmetros.

Retorna `service` (`"didi"`), `version`, `read_only` (`true`), `portfolio` (se as rotas da carteira estão ligadas), `routes` (um mapa de rota para a lista resumida de parâmetros, em que `*` marca os obrigatórios) e `notes` (as ressalvas gerais sobre preços e indicadores, mais as da carteira quando ela está ligada).

```sh
curl http://127.0.0.1:8777/v1
```

### `GET /v1/status`

Resumo da base. Sem parâmetros.

Retorna `revision`, `instruments`, `observations`, `first_date`, `last_date`, `today`, `weekdays_behind` (dias úteis entre o último pregão da base e hoje; feriados contam), `imports`, `failed_imports`, `last_import_at`, `open_conflicts` e `note`. Com a carteira ligada, traz também `portfolio`, com contagens e datas apenas (`portfolios`, `movements`, `cancelled`, `first_date`, `last_date`, `note`), nunca valores.

```sh
curl http://127.0.0.1:8777/v1/status
```

Resposta ilustrativa:

```json
{
  "revision": 42,
  "instruments": 5200,
  "observations": 3100000,
  "first_date": "2020-01-02",
  "last_date": "2025-06-30",
  "today": "2025-07-01",
  "weekdays_behind": 1,
  "imports": 18,
  "failed_imports": 0,
  "last_import_at": "2025-07-01T09:12:44Z",
  "open_conflicts": 0,
  "note": "...",
  "portfolio": {"portfolios": 1, "movements": 24, "cancelled": 0, "first_date": "2023-02-10", "last_date": "2025-06-12", "note": "..."}
}
```

### `GET /v1/coverage`

O que a base contém: cotações, eventos e séries de referência.

| Parâmetro | Obrigatório | Significado |
|---|---|---|
| `codneg` | não | Ticker; quando dado, a resposta detalha cada série dele. |
| `tpmerc` | não | Tipo de mercado. |
| `codbdi` | não | Código BDI. |
| `granularity` | não | `year` (padrão) ou `month`. |

Retorna `revision`, `instruments`, `observations`, `first_date`, `last_date`, `buckets` (lista de `period` e `count`), `per_instrument` (só com `codneg`), `note`; `events`, com a cobertura da base de eventos (`events` por fonte, tipo e estado; `documents` por estado; `first_com_date`, `last_com_date`, `open_proposals`, `orphan_events`, `unsettled_refiled_acts`, `reviewed_pairs`, `known_gaps`); e `reference_series` (lista de `series`, `first`, `last`, `points`).

Consulte esta rota antes de concluir que um dado não existe. Leia `known_gaps`: distribuições de FIIs, BDRs e ETFs, por exemplo, só estão na base se foram importadas manualmente.

```sh
curl 'http://127.0.0.1:8777/v1/coverage?codneg=PETR4&granularity=month'
```

### `GET /v1/imports`

Histórico de importações, da mais recente para a mais antiga.

| Parâmetro | Obrigatório | Significado |
|---|---|---|
| `status` | não | `completed`, `failed` ou `noop`. |
| `limit` | não | Linhas por página (padrão 50, teto 500). |
| `before_id` | não | Somente importações com id menor que este. |

Retorna `revision`, `imports` e `next_before_id`. Cada importação traz `id`, `file_name`, `sha256`, `status`, `revision`, `generated_on`, `started_at`, `finished_at`, as contagens `records_total`, `accepted`, `duplicated`, `conflicted`, `out_of_scope`, `rejected`, `open_conflicts`, e `note`.

```sh
curl 'http://127.0.0.1:8777/v1/imports?status=completed&limit=10'
```

## Instrumentos e séries

### `GET /v1/instruments`

Procura instrumentos por ticker (prefixo), nome resumido (trecho) ou ISIN exato (o código internacional do papel).

| Parâmetro | Obrigatório | Significado |
|---|---|---|
| `text` | não | Texto procurado. |
| `tpmerc` | não | Tipo de mercado. |
| `codbdi` | não | Código BDI. |
| `limit` | não | Linhas por página (padrão 50, teto 500). |
| `cursor` | não | Continuação de uma página anterior. |
| `group_by` | não | Agrega em vez de listar: `codbdi`, `especi` ou `codbdi,especi`. |

Retorna `revision`, `total_matching` (antes da paginação), `instruments`, `next_cursor` e, com `group_by`, `groups`. Cada instrumento traz `id`, `codneg`, `tpmerc`, `codbdi`, `nomres` (nome resumido), `especi` (especificação do papel), `codisi` (ISIN), `first_date`, `last_date` e `observations`.

```sh
curl 'http://127.0.0.1:8777/v1/instruments?text=PETR&codbdi=02'
```

### `GET /v1/history`

Série diária bruta: preços nominais, como cotados no dia, sem ajuste por proventos, desdobramentos ou inflação.

| Parâmetro | Obrigatório | Significado |
|---|---|---|
| `codneg` | **sim** | Ticker. |
| `tpmerc` | não | Tipo de mercado. |
| `codbdi` | não | Código BDI. |
| `from` | não | Primeira data, inclusive. |
| `to` | não | Última data, inclusive. |
| `limit` | não | Linhas por página (padrão 500, teto 5000). |
| `cursor` | não | Continuação de uma página anterior. |

Retorna `revision`, `instruments` (o que o filtro encontrou; lista vazia significa ticker desconhecido), `from`, `to`, `items`, `next_cursor` e `notes`. Cada item traz `instrument_id`, `trade_date`, `codneg`, `tpmerc`, `codbdi`, `nomres` (nome resumido), `especi` (especificação do papel), `codisi` (ISIN), `dismes` (número de distribuição), `currency`, `fatcot` (fator de cotação: `1000` significa preço por lote de mil), `open`, `high`, `low`, `average`, `close`, `bid`, `ask`, `trades`, `quantity` (unidades negociadas), `volume` (volume financeiro) e a procedência (`import_id`, `line`).

Uma data sem item significa "sem observação na base", não zero.

```sh
curl 'http://127.0.0.1:8777/v1/history?codneg=PETR4&codbdi=02&from=2025-06-01&to=2025-06-30'
```

Resposta ilustrativa (um item):

```json
{
  "revision": 42,
  "instruments": [{"id": 310, "codneg": "PETR4", "tpmerc": "010", "codbdi": "02", "nomres": "PETROBRAS", "especi": "PN  N2", "codisi": "BRPETRACNPR6", "first_date": "2020-01-02", "last_date": "2025-06-30", "observations": 1362}],
  "from": "2025-06-01",
  "to": "2025-06-30",
  "items": [
    {"instrument_id": 310, "codneg": "PETR4", "tpmerc": "010", "codbdi": "02", "trade_date": "2025-06-02", "nomres": "PETROBRAS", "especi": "PN  N2", "currency": "R$", "fatcot": 1, "codisi": "BRPETRACNPR6", "dismes": "100", "open": "31.20", "high": "31.75", "low": "31.02", "average": "31.40", "close": "31.58", "bid": "31.57", "ask": "31.58", "trades": 41250, "quantity": 28400000, "volume": "891760000.00", "import_id": 17, "line": 912}
  ],
  "notes": ["..."]
}
```

### `GET /v1/adjusted`

Série diária ajustada por eventos corporativos.

| Parâmetro | Obrigatório | Significado |
|---|---|---|
| `codneg` | **sim** | Ticker. |
| `tpmerc` | não | Tipo de mercado. |
| `codbdi` | não | Código BDI. |
| `from` | não | Primeira data, inclusive. |
| `to` | não | Última data, inclusive. |
| `mode` | não | `all` (padrão; eventos em ações e distribuições em dinheiro) ou `stock` (só eventos que mudam a quantidade de ações). |
| `strict` | não | Booleano. Com `true`, qualquer trecho não ajustável vira erro `422 unadjustable`. |
| `limit` | não | Linhas por página (padrão 500, teto 5000). |
| `cursor` | não | Continuação de uma página anterior. |

Retorna `revision`, `method`, `mode`, `instruments`, `from`, `to`, `items`, `next_cursor`, `events_used` (os eventos aplicados), `unadjustable` (trechos sem ajuste, com `from`, `to`, `event_id` e `reason`) e `notes`. Cada item tem todos os campos de `/v1/history` mais `factor` (o multiplicador acumulado), `adj_open`, `adj_high`, `adj_low`, `adj_average`, `adj_close`, `adj_bid`, `adj_ask` (texto decimal com seis casas), `adj_quantity` e `adjustable`. Nos itens com `adjustable: false`, os campos `adj_*` não aparecem.

```sh
curl 'http://127.0.0.1:8777/v1/adjusted?codneg=PETR4&codbdi=02&from=2024-01-01&mode=all'
```

### `GET /v1/latest`

Última observação de cada ticker.

| Parâmetro | Obrigatório | Significado |
|---|---|---|
| `codnegs` | **sim** | Tickers separados por vírgula. |
| `tpmerc` | não | Tipo de mercado. |
| `codbdi` | não | Código BDI. |

Retorna `revision`, `quotes` (cada um com `instrument` e `latest`, uma observação no formato de `/v1/history`), `not_found` (tickers sem instrumento na base) e `notes`. "Última" é a última importada: confira `latest.trade_date`.

```sh
curl 'http://127.0.0.1:8777/v1/latest?codnegs=PETR4,VALE3&codbdi=02'
```

### `GET /v1/events`

Eventos corporativos de um papel: proventos em dinheiro, desdobramentos, grupamentos, bonificações.

| Parâmetro | Obrigatório | Significado |
|---|---|---|
| `codneg` ou `isin` | **sim** (um dos dois) | Ticker ou ISIN. |
| `from` | não | Data-com (último dia com direito ao evento) maior ou igual a esta. |
| `to` | não | Data-com menor ou igual a esta. |
| `types` | não | Lista: `dividendo`, `jcp`, `rendimento`, `provento_dinheiro`, `desdobramento`, `grupamento`, `bonificacao`. |
| `statuses` | não | Lista: `proposto`, `confirmado`, `rejeitado`, `cancelado`. Padrão: `confirmado` e `proposto`. |
| `limit` | não | Máximo de linhas (padrão 200, teto 5000). |
| `after_id` | não | Somente eventos com id maior que este. |

Retorna `revision`, `isins` (os ISINs a que o filtro correspondeu), `events`, `next_after_id` e `notes`. Cada evento traz `id`, `isin`, `type`, `status`, `source`, `approval_date`, `com_date`, `ex_date`, `ex_date_derived` (data-ex inferida do calendário de pregões da base), `payment_date`, `value` (valor bruto por unidade, em texto decimal), `currency`, `factor_num` e `factor_den` (eventos em ações: quantidade nova = antiga × num ÷ den), `document_id` e `reason`.

Para FIIs, BDRs e ETFs, uma lista vazia significa "não importado", não "não pagou". Veja [Eventos corporativos](events.md).

```sh
curl 'http://127.0.0.1:8777/v1/events?codneg=PETR4&from=2024-01-01&types=dividendo,jcp'
```

## Análise

Estas rotas devolvem estatísticas derivadas e fatos datados. Nenhuma delas recomenda compra, venda ou manutenção de ativos ([ADR-0001](../design/adr/0001-recomendacoes.md)).

### `GET /v1/indicators`

Retorno, CAGR (taxa composta anual), volatilidade, drawdown (queda do pico ao vale) e médias móveis.

| Parâmetro | Obrigatório | Significado |
|---|---|---|
| `codneg` | **sim** | Ticker. |
| `tpmerc` | não | Tipo de mercado. |
| `codbdi` | não | Código BDI; necessário quando o ticker tem mais de uma série. |
| `from` | não | Primeira data, inclusive. |
| `to` | não | Última data, inclusive. |
| `source` | não | `adjusted` (padrão) ou `raw`. |
| `mode` | não | Modo do ajuste quando a fonte é `adjusted`: `all` (padrão) ou `stock`. |
| `rolling` | não | Booleano; inclui as linhas diárias. |
| `windows` | não | Janelas das médias móveis, em pregões, separadas por vírgula (padrão `21,50,200`). |
| `vol_window` | não | Janela da volatilidade móvel, em pregões (padrão 21). |

Retorna `revision`, `source`, `mode`, `instrument`, `requested` e `covered` (janela pedida e trecho efetivamente usado), `clipped` e `clip_reason` (um trecho anterior da janela não pôde ser ajustado e ficou de fora), `events_used`, `unadjustable`, `summary`, `rolling`, `params` e `notes`.

`summary` traz `from`, `to`, `observations`, `first_close`, `last_close`, `total_return`, `cagr`, `volatility` (anualizada), `max_drawdown` (fração negativa) com `max_drawdown_peak` e `max_drawdown_trough`, `high`/`high_date`, `low`/`low_date`, `best_day`/`best_day_date` e `worst_day`/`worst_day_date`. Cada linha de `rolling` traz `date`, `close`, `return`, `log_return`, `averages`, `volatility`, `drawdown` e `cumulative_return`.

```sh
curl 'http://127.0.0.1:8777/v1/indicators?codneg=PETR4&codbdi=02&from=2024-01-01&windows=21,200'
```

### `GET /v1/signals`

Condições factuais e datadas de um instrumento.

| Parâmetro | Obrigatório | Significado |
|---|---|---|
| `codneg` | **sim** | Ticker. |
| `tpmerc` | não | Tipo de mercado. |
| `codbdi` | não | Código BDI; necessário quando o ticker tem mais de uma série. |
| `today` | não | Data que ancora os sinais do tipo "dias desde" (padrão: hoje). |

Retorna `revision`, `instrument`, `as_of` (a última observação), `today`, `signals`, `unavailable` (sinais que não puderam ser calculados, com `name` e `reason`) e `notes`. Cada sinal traz `name`, `value`, `unit` (`ratio`, `ratio_annualized`, `brl`, `days`, `count`, `boolean`), `as_of`, `window`, `source` (`adjusted`, `raw`, `events`, `calendar`) e `detail`.

```sh
curl 'http://127.0.0.1:8777/v1/signals?codneg=VALE3&codbdi=02'
```

### `GET /v1/screen`

Lista os instrumentos cujos sinais satisfazem os critérios de quem chama. Não há listas prontas nem critérios embutidos ([PRD-F12](../design/PRD-F12-TRIAGEM.md); regra 2-A do ADR-0001).

| Parâmetro | Obrigatório | Significado |
|---|---|---|
| `where` | não | Critério `SINAL OP NÚMERO`. Repetível; os critérios são unidos por E. |
| `order` | não | `SINAL:asc` ou `SINAL:desc`. Sem ele, ordem alfabética por ticker. |
| `codbdi` | não | Código BDI do universo (padrão `02`, lote padrão; qualquer um quando `tickers` é dado). |
| `tpmerc` | não | Tipo de mercado do universo (padrão `010`, à vista). |
| `tickers` | não | Restringe o universo a estes tickers, separados por vírgula. |
| `max_stale_days` | não | Descarta instrumentos cuja última observação está a mais de N dias úteis do último pregão da base (padrão 5). |
| `limit` | não | Linhas por página (padrão 25, máximo 100). |
| `cursor` | não | Continuação de uma página anterior. |
| `today` | não | Data que ancora os sinais do tipo "dias desde" (padrão: hoje). |

**Sintaxe de `where`.** Um sinal, um operador e um número: `trailing_yield_12m>=0.06`. Os operadores são `>=`, `<=`, `>`, `<` e `=`; espaços em volta do operador são opcionais. O número é sempre um valor literal: não há fórmulas nem comparação entre dois sinais. Razões são frações (`0.06` é 6%). Para mais de um critério, repita o parâmetro (`where=A&where=B`) ou separe por vírgula dentro de um mesmo `where`.

**Sintaxe de `order`.** Um único sinal e a direção explícita, separados por dois pontos: `return_252d:desc`. Ordenar por mais de um sinal é recusado.

**Sinais aceitos** em `where` e `order`: `last_close`, `days_since_last_observation`, `median_volume_21d`, `distance_from_52w_high`, `distance_from_52w_low`, `at_52w_high`, `at_52w_low`, `return_21d`, `return_63d`, `return_126d`, `return_252d`, `return_ytd`, `distance_from_sma_21`, `distance_from_sma_50`, `distance_from_sma_200`, `realized_volatility_21d`, `realized_volatility_63d`, `drawdown_from_peak`, `trailing_distributions_12m`, `distributions_count_12m`, `trailing_yield_12m`.

Retorna `revision`, `today`, `summary` (uma frase que declara o que foi examinado, quantos instrumentos satisfazem os critérios e quantos não puderam ser avaliados), `universe` (`tpmerc`, `codbdi`, `tickers`, `max_stale_days`, `reference_date`, `size`, `excluded_stale`, `unknown_tickers`), `criteria`, `ordered_by` (`null` = alfabética), `columns` (os sinais presentes nas linhas), `matched` (total antes da paginação), `not_evaluated` (`reason`, `count`, `example`), `rows`, `next_cursor` e `notes`. Cada linha traz `codneg`, `codbdi`, `isin`, `name`, `especi`, `as_of` e `signals`, um mapa de nome do sinal para `value`, `unit` e `window`.

Os instrumentos em `not_evaluated` não satisfazem nem falham os critérios: falta a eles algum sinal necessário. Ao repassar o resultado, repasse também o `summary`.

No exemplo, os limites são apenas ilustração de critérios escolhidos por quem consulta:

```sh
curl -G 'http://127.0.0.1:8777/v1/screen' \
  --data-urlencode 'where=median_volume_21d>=1000000' \
  --data-urlencode 'where=trailing_yield_12m>=0.06' \
  --data-urlencode 'order=trailing_yield_12m:desc' \
  --data-urlencode 'limit=20'
```

Resposta ilustrativa (uma linha):

```json
{
  "revision": 42,
  "today": "2025-07-01",
  "summary": "...",
  "universe": {"tpmerc": "010", "codbdi": "02", "max_stale_days": 5, "reference_date": "2025-06-30", "size": 480, "excluded_stale": 35, "unknown_tickers": []},
  "criteria": [
    {"signal": "median_volume_21d", "op": ">=", "value": 1000000},
    {"signal": "trailing_yield_12m", "op": ">=", "value": 0.06}
  ],
  "ordered_by": {"signal": "trailing_yield_12m", "direction": "desc"},
  "columns": ["median_volume_21d", "trailing_yield_12m"],
  "matched": 31,
  "not_evaluated": [{"reason": "...", "count": 12, "example": "..."}],
  "rows": [
    {"codneg": "XXXX3", "codbdi": "02", "isin": "BRXXXXACNOR0", "name": "EXEMPLO", "especi": "ON", "as_of": "2025-06-30",
     "signals": {"median_volume_21d": {"value": 15300000, "unit": "brl", "window": "21 observations"}, "trailing_yield_12m": {"value": 0.0712, "unit": "ratio", "window": "com dates in (2024-06-30, 2025-06-30]"}}}
  ],
  "next_cursor": "...",
  "notes": ["..."]
}
```

### `GET /v1/compare`

Ativo contra benchmark, nas datas em comum.

| Parâmetro | Obrigatório | Significado |
|---|---|---|
| `codneg` | **sim** | Ticker do ativo. |
| `tpmerc` | não | Tipo de mercado do ativo. |
| `codbdi` | não | Código BDI do ativo. |
| `benchmark` | não | `CDI`, `SELIC` ou um ticker da base; ETFs servem de aproximação de índices (`BOVA11` ≈ Ibovespa). |
| `from` | não | Primeira data, inclusive. |
| `to` | não | Última data, inclusive. |
| `source` | não | Lado do ativo: `adjusted` (padrão) ou `raw`. |

Retorna `revision`, `from`, `to`, `observations` (datas em comum), `asset` e `benchmark` (cada um com `name`, `kind` — `instrument` ou `rate_index` —, `source`, `describes`, `events_used` e um `summary` como o de `/v1/indicators`), `excess_return` (ativo − benchmark), `relative_return` ((1 + ativo) ÷ (1 + benchmark) − 1), `excess_cagr`, `beta`, `correlation` e `notes`.

`CDI` e `SELIC` exigem as séries do Banco Central na base (`didi rates update`).

```sh
curl 'http://127.0.0.1:8777/v1/compare?codneg=ITUB4&codbdi=02&benchmark=CDI&from=2023-01-01'
```

### `GET /v1/rates`

Cobertura das séries de referência do Banco Central (CDI, SELIC, IPCA). Sem parâmetros.

Retorna `revision` e `reference_series`, uma lista de `series`, `first`, `last` e `points`.

```sh
curl http://127.0.0.1:8777/v1/rates
```

### `GET /v1/real`

Retorno nominal contra retorno deflacionado pelo IPCA, em meses inteiros.

| Parâmetro | Obrigatório | Significado |
|---|---|---|
| `codneg` | **sim** | Ticker. |
| `tpmerc` | não | Tipo de mercado. |
| `codbdi` | não | Código BDI. |
| `from` | não | Primeira data, inclusive. |
| `to` | não | Última data, inclusive. |
| `source` | não | Lado nominal: `adjusted` (padrão) ou `raw`. |
| `series` | não | Série deflatora (padrão `IPCA`). |

Retorna `revision`, `instrument`, `source`, `from` e `to` (a janela nominal efetiva), `nominal` (`total_return`, `cagr`), `inflation` (`series`, `from_month`, `to_month`, `months`, `accumulated`, `last_published`), `real_total_return` ((1 + nominal) ÷ (1 + inflação) − 1), `real_cagr`, `clipped`, `clip_reason` e `notes`.

```sh
curl 'http://127.0.0.1:8777/v1/real?codneg=PETR4&codbdi=02&from=2021-01-01&to=2024-12-31'
```

## Carteira

Estas rotas só existem quando o servidor sobe sem `--no-portfolio`. Elas servem os registros que você mesmo fez (movimentos digitados ou importados) e o que se deriva deles com os eventos confirmados da base. Não são dados de corretora nem apuração de imposto. Estimativas e premissas vêm declaradas (`estimated`, `implicit`, `fees_informed`, `stale_days`, `warnings`) e devem acompanhar o dado. O modelo está em [Carteira](portfolio.md).

Em todas, `portfolio` é o nome da carteira; sem ele, vale `principal`. Um nome inexistente devolve `404 unknown_portfolio`.

### `GET /v1/portfolios`

Lista as carteiras. Sem parâmetros.

Retorna `revision` e `portfolios`, cada uma com `id`, `name`, `description`, `currency`, `created_at`, `movements` (ativos), `first_date` e `last_date`.

```sh
curl http://127.0.0.1:8777/v1/portfolios
```

### `GET /v1/portfolio/positions`

Posições, custo médio, valor de mercado, caixa e fluxos em uma data.

| Parâmetro | Obrigatório | Significado |
|---|---|---|
| `portfolio` | não | Nome da carteira. |
| `at` | não | Data de referência (padrão: última observação da base). |

Retorna `revision`, `portfolio`, `at`, `positions`, `closed` (posições encerradas), `cash`, os totais `total_cost`, `total_market_value`, `total_value` (mercado + caixa), `total_unrealized`, `total_realized`, `total_income_estimated`, `total_income_recorded`, os fluxos `deposits`, `withdrawals`, `implicit_deposits`, `transfers_in`, `transfers_out`, a lista `flows`, `events_applied`, `warnings` e `notes`.

Cada posição traz `isin`, `codneg`, `quantity`, `cost`, `average_price` (custo ÷ quantidade; é o custo médio da carteira, não necessariamente o fiscal), `fees_informed`, `pending_fractions`, `last_close`, `last_close_date`, `stale_days` (dias úteis entre a última cotação e a data de referência), `market_value`, `unrealized`, `realized`, `income_estimated`, `income_recorded` e `events_applied`.

```sh
curl 'http://127.0.0.1:8777/v1/portfolio/positions?at=2024-12-30'
```

### `GET /v1/portfolio/performance`

Desempenho: TWR (retorno ponderado pelo tempo), MWR (retorno ponderado pelo dinheiro, taxa anual do tipo XIRR), risco e componentes do resultado.

| Parâmetro | Obrigatório | Significado |
|---|---|---|
| `portfolio` | não | Nome da carteira. |
| `from` | não | Primeira data (padrão: primeiro movimento). |
| `to` | não | Última data (padrão: última observação da base). |
| `benchmark` | não | `CDI`, `SELIC` ou um ticker da base; vazio = sem comparação. |
| `real` | não | Booleano; deflaciona o TWR pelo IPCA (meses inteiros). |
| `rolling` | não | Booleano; inclui as linhas diárias. |
| `cash_mode` | não | `implicit` (padrão; posições + caixa, aportes implícitos como fluxos) ou `none` (só os ativos). |

Retorna `revision`, `portfolio`, `cash_mode`, `requested`, `base_date` (o pregão anterior a `from`, onde o índice vale 1), `from`, `to`, `observations`, `start_value`, `end_value`, `deposits`, `withdrawals`, `implicit_deposits`, `transfers_in`, `transfers_out`, `net_flows`, `result` (`total`, `realized`, `income`, `unrealized`), `twr`, `mwr` (ausente quando não pode ser resolvido; `mwr_note` diz por quê), `summary` (CAGR, volatilidade, drawdown e extremos sobre o índice do TWR), `benchmark` (uma comparação como a de `/v1/compare`), `real`, `flows`, `rolling`, `warnings` e `notes`. Cada linha de `rolling` traz `date`, `market_value`, `cash`, `value`, `flow`, `return`, `index` e `drawdown`.

```sh
curl 'http://127.0.0.1:8777/v1/portfolio/performance?from=2024-01-01&benchmark=CDI&real=true'
```

### `GET /v1/portfolio/income`

Proventos da carteira: estimados (eventos confirmados × posição na data-com) e registrados.

| Parâmetro | Obrigatório | Significado |
|---|---|---|
| `portfolio` | não | Nome da carteira. |
| `from` | não | Primeira data de crédito. |
| `to` | não | Última data de crédito (padrão: última observação da base). |
| `by` | não | Agrupa por `month`, `type` ou `isin`. |

Retorna `revision`, `portfolio`, `from`, `to`, `by`, `items`, `groups`, `total_gross`, `total_withholding`, `total_net`, `total_estimated`, `total_recorded`, `warnings` e `notes`. Cada item traz `date` (data de crédito), `isin`, `codneg`, `type`, `event_id` ou `movement_id`, `quantity`, `com_date`, `unit_value`, `gross`, `withholding` (IRRF, o imposto retido na fonte; calculado só para JCP, os juros sobre capital próprio), `net`, `estimated`, `superseded` (estimativa substituída por um provento registrado), `credited_on` (`payment`, `ex` ou `recorded`) e `description`.

```sh
curl 'http://127.0.0.1:8777/v1/portfolio/income?from=2024-01-01&by=month'
```

### `GET /v1/portfolio/statement`

Extrato cronológico com saldo de caixa corrente.

| Parâmetro | Obrigatório | Significado |
|---|---|---|
| `portfolio` | não | Nome da carteira. |
| `from` | não | Primeira data. |
| `to` | não | Última data (padrão: última observação da base). |

Retorna `revision`, `portfolio`, `from`, `to`, `entries`, `flows`, `cash`, `warnings` e `notes`. Cada lançamento traz `date`, `kind` (`movement`, `event`, `income` ou `flow`), `type`, `movement_id` ou `event_id`, `isin`, `codneg`, `quantity_delta`, `cash_delta`, `cash_after`, `implicit`, `estimated` e `description`.

```sh
curl 'http://127.0.0.1:8777/v1/portfolio/statement?from=2024-01-01&to=2024-12-31'
```

### `GET /v1/portfolio/sales`

Vendas de um período, por mês e classe de ativo, com o resultado realizado. É insumo para trabalho fiscal, não apuração de imposto.

| Parâmetro | Obrigatório | Significado |
|---|---|---|
| `portfolio` | não | Nome da carteira. |
| `year` | não | Ano-calendário (alternativa a `from`/`to`). |
| `from` | não | Primeira data de negócio. |
| `to` | não | Última data de negócio. Sem `year` ou `to`, vale a data do último pregão na base ou hoje, se não houver observações. |

Retorna `revision`, `portfolio`, `from`, `to`, `items`, `months` (cada mês com seus totais e a quebra `classes`), `by_class` (a janela inteira), `classes` (a classe de cada ISIN vendido), `total_gross`, `total_fees`, `total_net`, `total_cost`, `total_result`, `warnings` e `notes`. Cada venda traz `date`, `isin`, `codneg`, `class`, `class_source` (`rule` ou `override`), `type` (`venda` ou `venda_fracao`), `movement_id`, `quantity`, `fraction_quantity`, `price`, `gross`, `fees`, `net`, `cost` (custo médio baixado), `result` e `fees_informed`.

```sh
curl 'http://127.0.0.1:8777/v1/portfolio/sales?year=2024'
```

### `GET /v1/portfolio/classes`

Classe de ativo de cada ISIN que aparece no livro.

| Parâmetro | Obrigatório | Significado |
|---|---|---|
| `portfolio` | não | Nome da carteira. |

Retorna `revision`, `portfolio`, `classes`, `warnings` e `notes`. Cada classe traz `isin`, `codneg`, `class` (`acao`, `unit`, `bdr`, `fii`, `fiagro`, `etf`, `cota`, `direito`, `recibo`, `bonus`, `desconhecida`), `source` (`rule` ou `override`), `rule`, `tokens`, `bdis`, `note`, `warning` e `rule_class` (o que a regra diria, quando há uma correção em vigor).

```sh
curl http://127.0.0.1:8777/v1/portfolio/classes
```

### `GET /v1/portfolio/movements`

Movimentos como foram registrados.

| Parâmetro | Obrigatório | Significado |
|---|---|---|
| `portfolio` | não | Nome da carteira. |
| `from` | não | Primeira data. |
| `to` | não | Última data. |
| `all` | não | Booleano; inclui os cancelados. |

Retorna `revision`, `portfolio` e `movements`. Cada movimento traz `id`, `type` (`compra`, `venda`, `subscricao`, `transferencia_entrada`, `transferencia_saida`, `venda_fracao`, `provento_recebido`, `aporte`, `retirada`), `trade_date`, `isin`, `codneg`, `quantity`, `price`, `fees`, `value`, `event_id`, `account`, `note`, `source`, `status` (`ativo` ou `cancelado`), `reason` e `created_at`.

```sh
curl 'http://127.0.0.1:8777/v1/portfolio/movements?from=2024-01-01&all=true'
```

## Veja também

- [Referência da linha de comando](cli.md)
- [Servidor MCP](mcp.md)
- [Pacote Go](go-package.md)
- [Sinais e triagem](signals-and-screening.md)
- [Carteira](portfolio.md)
