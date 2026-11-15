# Servidor MCP para assistentes

**Idioma:** Português · [English](../en/mcp.md)

Esta página mostra como ligar o Didi a um assistente de IA pelo protocolo MCP, lista as 17 tools que o servidor expõe com todos os parâmetros e explica os avisos que o servidor entrega ao assistente junto com os dados. É para quem quer fazer perguntas em linguagem natural sobre a própria base e para quem integra o Didi a um cliente MCP.

## O que é MCP e por que o Didi o expõe

O MCP (Model Context Protocol) é um protocolo aberto pelo qual um assistente chama "tools" (funções com nome, descrição e parâmetros) oferecidas por um programa externo. O Didi traz um servidor MCP embutido: o assistente passa a consultar a **sua base local** de cotações, eventos corporativos, taxas de referência e carteira, em vez de responder de memória. A resposta vem com data, cobertura e proveniência, e o que não está na base aparece como ausente, não como um número inventado.

O servidor é **somente leitura**. Importar arquivos, confirmar eventos e registrar movimentos da carteira continuam sendo comandos da CLI ([Referência da CLI](cli.md)).

## Como rodar

```sh
didi mcp
```

O servidor fala MCP por stdio (entrada e saída padrão). Você normalmente não o executa à mão: o cliente MCP inicia o processo e conversa com ele. Ao subir, o servidor escreve uma linha de diagnóstico na saída de erro com o diretório de dados e a revisão da base; a saída padrão fica reservada ao protocolo.

| Flag | Efeito |
| --- | --- |
| `--no-portfolio` | Não registra as cinco tools da carteira (`get_portfolio_*`) e omite o bloco `portfolio` de `get_coverage`. |

O diretório de dados é o mesmo da CLI: `~/.didi`, a variável `DIDI_HOME` ou a flag global `--data DIR`, que vem antes do comando (`didi --data DIR mcp`).

## Como registrar em um cliente

### Claude Code

```sh
claude mcp add didi -- /caminho/para/didi mcp
```

Para esconder a carteira, acrescente a flag ao final: `claude mcp add didi -- /caminho/para/didi mcp --no-portfolio`.

### Claude Desktop

No arquivo `claude_desktop_config.json`:

```json
{
  "mcpServers": {
    "didi": { "command": "/caminho/para/didi", "args": ["mcp"] }
  }
}
```

### Outros clientes

Qualquer cliente MCP que inicie um servidor stdio serve: o comando é o caminho do binário `didi` e o argumento é `mcp`.

Depois de atualizar o binário do Didi, **reinicie o cliente**. O processo do servidor e a lista de tools são carregados quando o cliente inicia; sem reiniciar, o assistente continua falando com a versão antiga.

## Referência das tools

São 17 tools, todas somente leitura. Nas tabelas, "Obrig." indica se o parâmetro é obrigatório. Datas são sempre `YYYY-MM-DD`.

Três parâmetros se repetem em quase todas:

- `codneg`: o código de negociação (ticker), como `PETR4`.
- `tpmerc`: o tipo de mercado do arquivo da B3; `010` é o mercado à vista.
- `codbdi`: o código BDI, a classificação do papel no boletim diário da B3 (`02` lote padrão, `96` fracionário, `12` fundos imobiliários, `14` ETFs e outros fundos). O mesmo ticker pode existir com mais de um BDI; são séries diferentes.

### Catálogo e cotações

#### `search_instruments`

Encontra instrumentos (ticker + mercado + BDI) observados na base, com primeira e última data, número de linhas e `total_matching`. Com `group_by` devolve contagens por grupo em vez da lista, para perguntas do tipo "quantos" ou "de quais tipos".

| Parâmetro | Tipo | Obrig. | Significado |
| --- | --- | --- | --- |
| `text` | texto | não | Prefixo do ticker, trecho do nome resumido da empresa ou ISIN exato (o identificador internacional do papel, `BR...`). Vazio lista tudo, até o limite. |
| `tpmerc` | texto | não | Tipo de mercado, por exemplo `010`. |
| `codbdi` | texto | não | Código BDI. |
| `limit` | inteiro | não | Instrumentos por página (padrão 50, máximo 500). |
| `cursor` | texto | não | Cursor opaco vindo de `next_cursor` da página anterior. |
| `group_by` | texto | não | Agrega em vez de listar: `codbdi`, `especi` ou `codbdi,especi`. Devolve `groups` com contagens e intervalos de datas. |

#### `get_price_history`

Série diária de um ticker, como negociada: abertura, máxima, mínima, médio, fechamento, melhor oferta de compra e de venda, número de negócios, quantidade e volume financeiro. O resultado é paginado; uma lista `instruments` vazia significa ticker desconhecido, e `items` vazio com `instruments` preenchido significa nenhuma observação no intervalo.

| Parâmetro | Tipo | Obrig. | Significado |
| --- | --- | --- | --- |
| `codneg` | texto | sim | Ticker. |
| `tpmerc` | texto | não | Filtro de tipo de mercado (padrão: todos os da base). |
| `codbdi` | texto | não | Filtro de BDI; use quando o ticker tem mais de uma série. |
| `from` | texto | não | Primeira data, inclusiva. Vazio = desde a primeira observação. |
| `to` | texto | não | Última data, inclusiva. Vazio = até a última observação. |
| `limit` | inteiro | não | Linhas por página (padrão 500, máximo 5000). |
| `cursor` | texto | não | Cursor de `next_cursor`. Vale para uma `revision` da base; se a base mudou, a tool devolve erro e a leitura recomeça. |

#### `get_latest_quotes`

A observação mais recente **na base** para cada ticker, sempre com a data. É o último pregão importado, não necessariamente o último pregão da bolsa. Tickers não encontrados vêm em `not_found`.

| Parâmetro | Tipo | Obrig. | Significado |
| --- | --- | --- | --- |
| `codnegs` | lista de texto | sim | Tickers a consultar. |
| `tpmerc` | texto | não | Filtro de tipo de mercado. |
| `codbdi` | texto | não | Filtro de BDI. |

#### `get_coverage`

O que a base contém: número de instrumentos e de observações, primeira e última data, contagem de linhas por ano ou por mês. A resposta traz também os blocos `events` (cobertura de eventos corporativos), `reference_series` (séries do Banco Central) e `portfolio` (apenas contagens; ausente com `--no-portfolio`).

| Parâmetro | Tipo | Obrig. | Significado |
| --- | --- | --- | --- |
| `codneg` | texto | não | Ticker a detalhar; vazio para a base inteira. |
| `tpmerc` | texto | não | Filtro de tipo de mercado. |
| `codbdi` | texto | não | Filtro de BDI. |
| `granularity` | texto | não | `year` (padrão) ou `month`. |

#### `list_imports`

Histórico de importações de arquivos COTAHIST (o arquivo de cotações históricas da B3), do mais recente para o mais antigo: nome, SHA-256, data de geração, situação, revisão da base depois da importação e contagens de registros. `open_conflicts` acima de zero significa que um arquivo discordou de dados já presentes e você ainda não decidiu qual manter.

| Parâmetro | Tipo | Obrig. | Significado |
| --- | --- | --- | --- |
| `status` | texto | não | `completed`, `failed` ou `noop`; vazio para todos. |
| `limit` | inteiro | não | Linhas por página (padrão 50). |
| `before_id` | inteiro | não | Devolve importações com id menor que este (use `next_before_id`). |

### Eventos corporativos e série ajustada

Os conceitos (data-com, JCP, estados `proposto` e `confirmado`, modos de ajuste) estão em [Eventos corporativos](events.md).

#### `get_corporate_events`

Eventos de um ticker ou ISIN, da data-com mais antiga para a mais recente: tipo, situação, datas de aprovação, com, ex e pagamento, valor bruto por unidade ou fator de quantidade, fonte e proveniência. Por padrão devolve `confirmado` e `proposto`.

| Parâmetro | Tipo | Obrig. | Significado |
| --- | --- | --- | --- |
| `codneg` | texto | não | Ticker; é resolvido para os ISINs observados para ele. |
| `isin` | texto | não | ISIN, alternativa a `codneg`. |
| `from` | texto | não | Data-com maior ou igual a esta. |
| `to` | texto | não | Data-com menor ou igual a esta. |
| `types` | lista de texto | não | Filtro: `dividendo`, `jcp`, `rendimento`, `provento_dinheiro`, `desdobramento`, `grupamento`, `bonificacao`. |
| `statuses` | lista de texto | não | Filtro: `confirmado`, `proposto`, `cancelado`, `rejeitado` (padrão: `confirmado` e `proposto`). |
| `limit` | inteiro | não | Linhas por página (padrão 200). |
| `after_id` | inteiro | não | Devolve eventos com id maior que este (use `next_after_id`). |

#### `get_adjusted_history`

Série diária com preços ajustados para trás pelos eventos confirmados: por linha, o `factor` acumulado, os preços e a quantidade ajustados e os campos brutos. O cabeçalho lista `events_used` e os trechos `unadjustable` (linhas com `adjustable=false` e sem preço ajustado). Paginada como `get_price_history`.

| Parâmetro | Tipo | Obrig. | Significado |
| --- | --- | --- | --- |
| `codneg` | texto | sim | Ticker. |
| `tpmerc` | texto | não | Filtro de tipo de mercado. |
| `codbdi` | texto | não | Filtro de BDI; use quando o ticker tem mais de uma série. |
| `from` | texto | não | Primeira data, inclusiva. |
| `to` | texto | não | Última data, inclusiva. |
| `mode` | texto | não | `all` (padrão: eventos de quantidade e proventos em dinheiro) ou `stock` (só eventos de quantidade). |
| `strict` | booleano | não | Falha em vez de devolver linhas que não podem ser ajustadas. |
| `limit` | inteiro | não | Linhas por página (padrão 500, máximo 5000). |
| `cursor` | texto | não | Cursor de `next_cursor`. |

### Indicadores e sinais

As convenções de cálculo estão em [Indicadores, benchmarks e retorno real](analytics.md) e em [Sinais e triagem](signals-and-screening.md).

#### `get_indicators`

Indicadores de retorno e risco de um ticker em uma janela, calculados em uma chamada: retorno total, CAGR, volatilidade anualizada, drawdown máximo com datas, máxima e mínima, melhor e pior dia. Opcionalmente, linhas diárias com médias móveis, volatilidade móvel e drawdown.

| Parâmetro | Tipo | Obrig. | Significado |
| --- | --- | --- | --- |
| `codneg` | texto | sim | Ticker. |
| `tpmerc` | texto | não | Filtro de tipo de mercado. |
| `codbdi` | texto | não | Filtro de BDI; obrigatório quando o ticker tem mais de uma série. |
| `from` | texto | não | Primeira data, inclusiva. |
| `to` | texto | não | Última data, inclusiva. |
| `source` | texto | não | `adjusted` (padrão) ou `raw`. |
| `mode` | texto | não | Modo do ajuste quando `source` é `adjusted`: `all` (padrão) ou `stock`. |
| `rolling` | booleano | não | Inclui as linhas diárias com SMA/EMA, volatilidade móvel e drawdown (pode ser grande). |
| `windows` | lista de inteiros | não | Janelas das médias móveis, em observações (padrão 21, 50, 200). |
| `vol_window` | inteiro | não | Janela da volatilidade móvel, em observações (padrão 21). |

#### `compare_with_benchmark`

Ativo contra benchmark nas datas comuns às duas séries: retorno total, CAGR, volatilidade e drawdown máximo de cada perna, retorno em excesso, retorno relativo, CAGR em excesso, beta e correlação.

| Parâmetro | Tipo | Obrig. | Significado |
| --- | --- | --- | --- |
| `codneg` | texto | sim | Ticker do ativo. |
| `tpmerc` | texto | não | Filtro de tipo de mercado do ativo. |
| `codbdi` | texto | não | Filtro de BDI do ativo; obrigatório quando o ticker tem mais de uma série. |
| `benchmark` | texto | não | `CDI`, `SELIC` ou um ticker da base usado como proxy de índice: `BOVA11` (padrão, ≈ Ibovespa), `SMAL11`, `IVVB11`. |
| `from` | texto | não | Primeira data, inclusiva. |
| `to` | texto | não | Última data, inclusiva. |
| `source` | texto | não | Perna do ativo: `adjusted` (padrão) ou `raw`. |

#### `get_real_return`

Retorno nominal e retorno real (deflacionado pelo IPCA) de um ticker em uma janela, com a inflação acumulada em meses inteiros.

| Parâmetro | Tipo | Obrig. | Significado |
| --- | --- | --- | --- |
| `codneg` | texto | sim | Ticker. |
| `tpmerc` | texto | não | Filtro de tipo de mercado. |
| `codbdi` | texto | não | Filtro de BDI; obrigatório quando o ticker tem mais de uma série. |
| `from` | texto | não | Primeira data, inclusiva. |
| `to` | texto | não | Última data, inclusiva. |
| `source` | texto | não | Perna nominal: `adjusted` (padrão) ou `raw`. |

#### `get_signals`

Condições factuais e datadas de um ticker, cada uma com valor, unidade, data de referência, janela e fonte. Os sinais que não puderam ser calculados vêm em `unavailable`, com o motivo.

| Parâmetro | Tipo | Obrig. | Significado |
| --- | --- | --- | --- |
| `codneg` | texto | sim | Ticker. |
| `tpmerc` | texto | não | Filtro de tipo de mercado. |
| `codbdi` | texto | não | Filtro de BDI; obrigatório quando o ticker tem mais de uma série. |
| `today` | texto | não | Data de referência para "dias desde" e "próximos pagamentos" (padrão: hoje). |

### Triagem

#### `screen_signals`

Devolve os instrumentos cujos sinais satisfazem critérios **dados por quem chama**, com os valores, o universo examinado e os instrumentos que não puderam ser avaliados. Responde "quais tickers estão nesta condição?" sem que o assistente precise escolher tickers de memória. Regras e leitura do resultado em [Sinais e triagem](signals-and-screening.md).

| Parâmetro | Tipo | Obrig. | Significado |
| --- | --- | --- | --- |
| `criteria` | lista de objetos | não | Critérios unidos por E. Cada objeto tem `signal` (um sinal escalar), `op` (`>=`, `<=`, `>`, `<` ou `=`) e `value` (número; razões são frações, 5% = 0.05), os três obrigatórios. Lista vazia devolve o universo inteiro. |
| `order_by` | texto | não | Um único sinal para ordenar; sem ele, a ordem é alfabética por ticker. Exige `direction`. |
| `direction` | texto | não | `asc` ou `desc`; obrigatório com `order_by`. |
| `codbdi` | texto | não | BDI do universo (padrão `02`, lote padrão; qualquer um quando `tickers` é informado). |
| `tpmerc` | texto | não | Tipo de mercado do universo (padrão `010`, à vista). |
| `tickers` | lista de texto | não | Restringe o universo a estes tickers. |
| `max_stale_days` | inteiro | não | Descarta instrumentos cuja última observação está mais do que este número de dias úteis antes do último pregão da base (padrão 5). |
| `limit` | inteiro | não | Linhas por página (padrão 25, máximo 100). |
| `cursor` | texto | não | `next_cursor` da página anterior, com os mesmos argumentos. |
| `today` | texto | não | Data de referência para "dias desde" (padrão: hoje). |

### Carteira

Estas cinco tools leem os movimentos que você registrou e o que o Didi deriva deles. Ficam ligadas por padrão e somem com `--no-portfolio`. Em todas, `portfolio` vazio significa a carteira `principal`. Conceitos em [Carteira](portfolio.md).

#### `get_portfolio_positions`

Posições de uma carteira em uma data: por ISIN, o ticker atual, quantidade, custo total, preço médio da carteira, frações pendentes, último fechamento com data e `stale_days`, valor de mercado, resultado não realizado e realizado, proventos estimados e registrados e eventos aplicados; além de caixa, totais, fluxos externos e avisos (`warnings`).

| Parâmetro | Tipo | Obrig. | Significado |
| --- | --- | --- | --- |
| `portfolio` | texto | não | Nome da carteira. |
| `at` | texto | não | Data de referência; vazio = última observação da base. |

#### `get_portfolio_performance`

Retorno de uma carteira em uma janela: TWR (retorno ponderado pelo tempo), MWR (retorno ponderado pelo dinheiro, XIRR anual), CAGR, volatilidade e drawdown do índice de TWR, o resultado em reais separado em realizado, proventos e não realizado, valores inicial e final e os fluxos.

| Parâmetro | Tipo | Obrig. | Significado |
| --- | --- | --- | --- |
| `portfolio` | texto | não | Nome da carteira. |
| `from` | texto | não | Primeira data, inclusiva; vazio = primeiro movimento. |
| `to` | texto | não | Última data, inclusiva; vazio = última observação da base. |
| `benchmark` | texto | não | `CDI`, `SELIC` ou um ticker da base usado como proxy de índice (`BOVA11` ≈ Ibovespa); vazio = sem comparação. |
| `real` | booleano | não | Também deflaciona o TWR pelo IPCA (meses inteiros). |
| `rolling` | booleano | não | Inclui as linhas diárias de valorização (valor, fluxo, retorno, índice, drawdown). |
| `cash_mode` | texto | não | `implicit` (padrão: posições mais caixa a 0%, aportes implícitos como fluxos) ou `none` (só ativos). |

#### `get_portfolio_income`

Proventos em dinheiro creditados a uma carteira em uma janela, um item por evento ou recebimento registrado: ticker, tipo, data de crédito, quantidade na data-com, valor bruto por unidade, bruto, retenção (IRRF sobre JCP), líquido e se é estimado ou registrado.

| Parâmetro | Tipo | Obrig. | Significado |
| --- | --- | --- | --- |
| `portfolio` | texto | não | Nome da carteira. |
| `from` | texto | não | Data de crédito maior ou igual a esta. |
| `to` | texto | não | Data de crédito menor ou igual a esta; vazio = última observação da base. |
| `by` | texto | não | Agrupamento: `month`, `type` ou `isin`; vazio = só os itens. |

#### `get_portfolio_statement`

Livro cronológico de uma carteira em uma janela: movimentos como registrados, eventos de quantidade aplicados na data-ex, créditos de proventos e fluxos de caixa, cada linha com as variações de quantidade e de caixa e o saldo de caixa corrente. Serve para explicar uma posição ou um número das outras tools.

| Parâmetro | Tipo | Obrig. | Significado |
| --- | --- | --- | --- |
| `portfolio` | texto | não | Nome da carteira. |
| `from` | texto | não | Primeira data, inclusiva. |
| `to` | texto | não | Última data, inclusiva; vazio = última observação da base. |

#### `get_portfolio_sales`

Vendas de uma carteira em uma janela, um item por venda (bruto, taxas informadas, líquido, custo médio baixado e resultado realizado), somadas por mês e por classe de ativo. É um **insumo** para a sua apuração de imposto, não uma apuração.

| Parâmetro | Tipo | Obrig. | Significado |
| --- | --- | --- | --- |
| `portfolio` | texto | não | Nome da carteira. |
| `year` | inteiro | não | Ano-calendário; alternativa a `from`/`to`. |
| `from` | texto | não | Data do negócio maior ou igual a esta. |
| `to` | texto | não | Data do negócio menor ou igual a esta; vazio = última observação da base. |

## O que o servidor diz ao assistente

As instruções do servidor e as descrições das tools carregam avisos que o assistente lê antes de responder. Eles existem para que a resposta não diga mais do que a base sabe. Vale conhecê-los para cobrar do assistente.

- **A cobertura depende do que você importou.** Antes de concluir que um dado não existe, o assistente deve consultar `get_coverage` ou o campo `instruments` da resposta.
- **Preços são nominais.** Os preços de `get_price_history` e `get_latest_quotes` são os do pregão, sem ajuste por proventos, desdobramentos, grupamentos ou inflação. Uma série de preços não é retorno total.
- **Moeda e fator de cotação por linha.** Cada linha traz sua moeda (`modref`) e seu fator de cotação (`fatcot`). Um `fatcot` de 1000 significa que o preço se refere a um lote de 1000 unidades; linhas com `fatcot` ou moeda diferentes não são diretamente comparáveis.
- **Ausência não é zero.** Uma data sem linha significa que não há observação na base para aquele instrumento; não é preço zero e nada é preenchido com o valor anterior.
- **Ticker não é identidade permanente.** A mesma empresa pode aparecer com códigos diferentes ao longo do tempo, e o Didi não faz essa reconciliação.
- **Volume não é quantidade.** Volume é o volume financeiro, em moeda; quantidade é o número de unidades negociadas.
- **"Última cotação" é a última importada.** O assistente deve comparar `trade_date` com a data de hoje antes de chamar um preço de "atual".
- **Eventos propostos não entram no ajuste.** Eventos com situação `proposto` foram sugeridos por um detector de saltos de preço e só entram na série ajustada depois que uma pessoa os confirma. Valores de proventos são brutos por unidade. A série ajustada é uma visão derivada, sem reinvestimento e sem imposto. A cobertura automática de proventos pela CVM começa em outubro de 2022; antes disso, só o que foi lançado à mão.
- **Proventos de FIIs, BDRs e ETFs dependem de importação manual.** Não há fonte automática: esses proventos só existem na base se você os importou com `didi events import-csv ARQUIVO --reason R`. Para esses papéis, "sem eventos" quer dizer "não importado", não "não pagou nada".
- **Sem recomendações.** O Didi não recomenda comprar, vender ou manter, e nada do que ele devolve é sinal de compra ou venda. Se você perguntar se deve comprar ou vender, o assistente deve apresentar os fatos e dizer com clareza que qualquer conclusão é dele, não do sistema, que não é aconselhamento de investimento e que não substitui um profissional habilitado. As razões estão no [ADR-0001](../design/adr/0001-recomendacoes.md).
- **O que relatar sempre.** As tools de análise pedem que o assistente informe o recorte efetivamente usado: em `get_indicators`, `source`, `covered`, `events_used` e `revision`; em `compare_with_benchmark`, `observations`, o `from`/`to` efetivo e o aviso de proxy; em `get_real_return`, o `from`/`to` efetivo, os meses acumulados e o recorte (`clipped`).
- **Dados da carteira são registros seus e são pessoais.** São movimentos que você digitou ou importou, não dados da corretora; todo o resto é derivado deles e dos eventos confirmados. Estimativas e premissas devem ser repetidas a você: proventos estimados (`estimated=true`), aportes implícitos (`implicit=true`), taxas não informadas, cotações defasadas (`stale_days`), bonificações sem valor declarado. O preço médio é o da carteira, não necessariamente o fiscal, e o Didi não apura imposto ([ADR-0002](../design/adr/0002-carteira-custo-caixa-imposto.md)). O assistente não deve repetir esses dados além do que você pediu nem tirar conselhos deles.

### O bloco obrigatório de `screen_signals`

A triagem tem uma obrigação própria, escrita ao final da descrição da tool. Toda resposta que use um resultado de `screen_signals`, inclusive quando o assistente segue adiante e monta uma lista curta, uma alocação ou uma carteira, deve conter:

1. O `summary` do resultado, reescrito no seu idioma: quantos instrumentos foram examinados e como o universo foi definido, quantos satisfazem os critérios e quantos **não puderam ser avaliados** e por quê. Estes últimos nem passam nem reprovam.
2. Os critérios usados, dizendo se cada número veio de você ou é uma premissa do próprio assistente. A base não guarda limiares, critérios nem listas prontas.
3. Que o resultado é o conjunto que satisfaz aqueles critérios, na ordem pedida, e **não** uma seleção, um ranking de qualidade ou uma carteira. Escolher entre as linhas, pesá-las e concluir é do assistente, não do sistema.

Uma resposta que mostra tickers obtidos pela triagem sem o item 1 esconde o que ficou de fora e está incompleta. A descrição também avisa que a base não tem classificação setorial nem fundamentos, e que, antes de confiar em `trailing_yield_12m`, o assistente deve olhar o bloco `events` de `get_coverage`: com `unsettled_refiled_acts` acima de zero, o mesmo provento pode estar contado duas vezes.

## Perguntas de exemplo

| Pergunta | Tools que respondem |
| --- | --- |
| "O que tem na minha base? Até que dia vão as cotações?" | `get_coverage` |
| "Quais tickers da Petrobras existem na base?" | `search_instruments` |
| "Quantos fundos imobiliários a base tem?" | `search_instruments` com `group_by` |
| "Qual foi o fechamento de VALE3 em março de 2024?" | `get_price_history` |
| "Qual a última cotação de ITUB4 e de BBDC4?" | `get_latest_quotes` |
| "Meu último arquivo foi importado sem conflitos?" | `list_imports` |
| "Quais proventos a PETR4 teve com data-com em 2025?" | `get_corporate_events` |
| "Me dê a série de MGLU3 ajustada por desdobramentos e grupamentos." | `get_adjusted_history` com `mode` = `stock` |
| "Qual foi o retorno e o maior drawdown de WEGE3 desde 2023?" | `get_indicators` |
| "Quanto rendeu PETR4 desde 2023 contra o CDI?" | `compare_with_benchmark` com `benchmark` = `CDI` |
| "ITSA4 ganhou da inflação nos últimos três anos?" | `get_real_return` |
| "A que distância TAEE11 está da máxima de 52 semanas? Quanto distribuiu em 12 meses?" | `get_signals` |
| "Quais ações do lote padrão têm volume mediano acima de R$ 5 milhões e estão mais de 20% abaixo do topo?" (critérios seus) | `screen_signals` |
| "Qual é a minha posição hoje e quanto está em caixa?" | `get_portfolio_positions` |
| "Quanto minha carteira rendeu em 2025 contra o CDI, e em termos reais?" | `get_portfolio_performance` com `benchmark` e `real` |
| "Quanto recebi de proventos por mês neste ano?" | `get_portfolio_income` com `by` = `month` |
| "Por que meu preço médio de BBAS3 é esse?" | `get_portfolio_statement` |
| "Quanto vendi por mês e por classe de ativo em 2025?" | `get_portfolio_sales` |

Nas perguntas de triagem, os números são seus. Se você não informar um limiar, o assistente tem de declarar o que usou como premissa dele.

## Privacidade

O servidor roda na sua máquina, lê apenas o diretório de dados local e conversa com o cliente por stdio; não abre porta de rede e não altera a base.

As tools da carteira expõem ao assistente os **seus próprios registros**: posições, movimentos, proventos e resultados. O que uma tool devolve entra na conversa com o assistente e é tratado conforme as regras do produto que você usa. Se você não quer a carteira ao alcance do assistente, registre o servidor com `--no-portfolio`: as cinco tools `get_portfolio_*` deixam de existir, as instruções do servidor não as mencionam e `get_coverage` não traz o bloco `portfolio`. As demais tools só devolvem dados de mercado, eventos e séries de referência.

## Veja também

- [Sinais e triagem](signals-and-screening.md)
- [Indicadores, benchmarks e retorno real](analytics.md)
- [Carteira](portfolio.md)
- [API HTTP](http-api.md)
- [ADR-0001: sem recomendações](../design/adr/0001-recomendacoes.md)
