# Referência da linha de comando

**Idioma:** Português · [English](../en/cli.md)

Esta página lista todos os comandos do `didi`, com sinopse, flags, valores padrão e um exemplo de cada. Ela serve a quem administra a base (importações, eventos, cópias de segurança) e a quem consulta os dados pelo terminal ou por scripts. Para aprender o fluxo passo a passo, comece por [Primeiros passos](getting-started.md); os termos usados aqui estão explicados em [Conceitos](concepts.md).

## Convenções

```sh
didi [--data DIR] [--json | --csv [--locale L]] <comando> [argumentos] [flags do comando]
```

### Flags globais

As flags globais vêm **antes** do nome do comando (`didi --json status`, não `didi status --json`).

| Flag | Padrão | Significado |
|---|---|---|
| `--data DIR` | `$DIDI_HOME` ou, se a variável não existir, `~/.didi` | Diretório de dados: banco de dados, arquivos originais e pasta `incoming`. |
| `--json` | desligado | Saída legível por máquina (JSON indentado) em vez do texto em colunas. Vale para todos os comandos que produzem resultado. |
| `--csv` | desligado | Saída CSV nos comandos de série: `query`, `adjusted`, `latest`, `events list`, `indicators --rolling`, `signals`, `screen`, e em `portfolio positions`, `statement`, `income`, `sales`, `classes` e `performance --rolling`. Se `--json` também for dado, o JSON prevalece. |
| `--locale L` | `en` | Dialeto do CSV: `en` (vírgula como separador, ponto decimal) ou `br` (ponto e vírgula como separador, vírgula decimal, fim de linha CRLF — abre direto no Excel ou no Google Planilhas em português). |

### Flags e argumentos

- Dentro de um comando, as flags podem vir antes ou depois dos argumentos posicionais: `didi query PETR4 --from 2024-01-01` e `didi query --from 2024-01-01 PETR4` são equivalentes.
- Flags aceitam um ou dois hifens (`-from` e `--from`).
- Datas são sempre `YYYY-MM-DD` (o formato compacto `AAAAMMDD` também é aceito).
- `didi <comando> -h` mostra as flags do comando; `didi -h` mostra a lista de comandos.

### Filtros de instrumento

Vários comandos aceitam os mesmos dois filtros, com os nomes dos campos do arquivo da B3:

| Flag | Significado |
|---|---|
| `--bdi` | `CODBDI`, o código BDI da B3, que separa os segmentos de negociação de um mesmo ticker (por exemplo `02` = lote padrão). |
| `--market` | `TPMERC`, o tipo de mercado (por exemplo `010` = mercado à vista). |

Um mesmo ticker pode ter mais de uma série na base (uma por combinação de mercado e BDI). Os comandos analíticos (`indicators`, `signals`, `compare`, `real`) exigem que o filtro identifique uma única série; quando há mais de uma, informe `--bdi`.

### Revisão da base

Quase toda saída traz `revision N`: um contador que aumenta a cada alteração da base (importação, evento confirmado, movimento de carteira). Cursores de paginação são presos à revisão em que foram emitidos; se a base mudar no meio de uma paginação, recomece a consulta.

### Códigos de saída

| Código | Quando |
|---|---|
| `0` | Sucesso. Também é o código de `didi -h`, `didi help`, `didi events -h`, `didi portfolio -h` e `didi rates -h`. |
| `1` | Erro de execução: a mensagem vai para a saída de erro como `didi: <mensagem>` (com `--json`, como `{"error": "<mensagem>"}`). Também quando `import` ou `update` terminam com algum arquivo que falhou. |
| `2` | Erro de uso: comando ou subcomando desconhecido, flag inválida, argumento obrigatório ausente, nenhum comando informado. `didi <comando> -h`, para os demais comandos, imprime as flags do comando e também termina com `2`. |

## Administração da base

### `didi import`

Importa arquivos COTAHIST (as séries históricas de cotações da B3), em `.TXT` ou `.ZIP`.

```sh
didi import [--no-keep] [--no-detect] <arquivo>...
```

| Flag | Padrão | Significado |
|---|---|---|
| `--no-keep` | desligado | Não copia o arquivo de origem para o diretório de dados. Por padrão o original é preservado. |
| `--no-detect` | desligado | Não roda o detector de saltos de preço depois da carga. Por padrão ele roda uma vez, no fim do comando (veja `events detect`). |

Cada arquivo gera um registro de importação. Linhas idênticas às que já existem contam como duplicadas; linhas que divergem de uma observação já gravada viram **conflitos**: o dado existente é mantido e a decisão fica com você (veja `conflicts` e `resolve`). Se algum arquivo falhar, os demais são processados e o comando termina com código `1`.

```sh
didi import ~/Downloads/COTAHIST_A2024.ZIP
```

Saída ilustrativa:

```
ok   COTAHIST_A2024.ZIP #12 in 9.4s
     records 2600000 · accepted 2600000 · duplicated 0 · conflicted 0 · out of scope 0 · revision 13
```

### `didi update`

Importa os arquivos novos de uma pasta de entrada e, opcionalmente, baixa da B3 os arquivos diários que faltam.

```sh
didi update [dir] [--download] [--from D] [--max-days N] [--events] [--rates] [--no-detect]
```

`dir` é a pasta de entrada; sem ele, usa-se `incoming` dentro do diretório de dados (`~/.didi/incoming`). Arquivos `COTAHIST*.ZIP` e `COTAHIST*.TXT` já importados são ignorados.

| Flag | Padrão | Significado |
|---|---|---|
| `--download` | desligado | Baixa da B3 os arquivos diários dos dias úteis desde a última observação da base. |
| `--from D` | última observação | Início da janela de download, **exclusivo**. |
| `--max-days N` | `30` | Recusa baixar mais dias úteis do que isso em uma execução. Acima do limite, importe antes um arquivo mensal ou anual. |
| `--events` | desligado | Também atualiza os eventos corporativos a partir da CVM (índices do ano corrente e do anterior, PDFs novos). O download de índices e documentos só acontece junto com `--download`; sem ele, são importados apenas os índices e PDFs já presentes em disco. |
| `--rates` | desligado | Também atualiza as séries de referência do Banco Central usadas em comparações: CDI e IPCA. |
| `--no-detect` | desligado | Não roda o detector de saltos de preço depois da carga. |

Se a janela exceder `--max-days`, o comando falha e sugere baixar manualmente `COTAHIST_A<ano>.ZIP` ou `COTAHIST_M<mm><ano>.ZIP` para a pasta de entrada.

```sh
didi update --download --events --rates
```

### `didi status`

Mostra um resumo da base: diretório de dados, revisão, cobertura, defasagem, importações, conflitos abertos e o bloco da carteira (somente contagens e datas, nunca valores).

```sh
didi status
```

Não tem flags. Saída ilustrativa:

```
data dir      ~/.didi
revision      42
coverage      2020-01-02 → 2025-06-30 · 5200 instruments · 3100000 observations
freshness     last trading day in base is 1 weekday(s) before today (2025-07-01)
imports       18 (0 failed), last completed 2025-07-01T09:12:44Z
conflicts     0 open
portfolio     1 portfolio(s) · 24 movement(s) · 2023-02-10 → 2025-06-12
```

A defasagem conta dias úteis de calendário; feriados entram na conta.

### `didi imports`

Lista o histórico de importações, da mais recente para a mais antiga.

```sh
didi imports [--status S] [--limit N] [--before ID]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--status` | todos | `completed`, `failed` ou `noop` (arquivo idêntico a um já importado). |
| `--limit` | `50` | Máximo de linhas (teto de 500). |
| `--before` | — | Somente importações com id menor que este; é assim que se pagina (`more: didi imports --before N`). |

```sh
didi imports --status failed
```

### `didi conflicts`

Lista os conflitos: observações de um arquivo novo que divergem do que já está gravado para o mesmo instrumento e data.

```sh
didi conflicts [--import ID] [--all] [--limit N]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--import` | todos | Somente os conflitos levantados por esta importação. |
| `--all` | desligado | Inclui os conflitos já resolvidos (por padrão, só os abertos). |
| `--limit` | `100` | Máximo de linhas. |

Cada conflito mostra apenas os campos que diferem, do lado existente e do lado recebido.

```sh
didi conflicts --import 12
```

### `didi resolve`

Decide conflitos abertos: aceita os valores recebidos ou mantém os existentes.

```sh
didi resolve (--accept-incoming | --keep-existing) (--import ID | --conflict IDS) --reason "motivo"
```

| Flag | Padrão | Significado |
|---|---|---|
| `--accept-incoming` | — | Substitui as observações gravadas pelos valores recebidos. |
| `--keep-existing` | — | Mantém as observações gravadas e fecha os conflitos. |
| `--import` | — | Resolve todos os conflitos abertos levantados por esta importação. |
| `--conflict` | — | Ids de conflito separados por vírgula. |
| `--reason` | — | Motivo; obrigatório, fica na trilha de auditoria. |

É preciso escolher exatamente uma das duas decisões. Se o conflito mudou desde que foi listado, o comando recusa e pede que você liste de novo antes de decidir.

```sh
didi resolve --import 12 --accept-incoming --reason "arquivo anual corrigido pela B3"
```

### `didi backup`

Grava uma cópia consistente do banco de dados e dos arquivos originais (inclui a carteira).

```sh
didi backup <diretório-vazio>
```

Não tem flags. O diretório de destino não pode conter um banco de dados. A cópia pode ser feita com a base em uso. Para restaurar, aponte `--data` para a cópia ou copie o diretório de volta. Detalhes em [Cópia de segurança](backup.md).

```sh
didi backup /Volumes/externo/didi-2025-07-01
```

## Consultas

### `didi search`

Procura instrumentos por ticker (prefixo), nome resumido (trecho) ou ISIN exato. O ISIN é o código internacional que identifica o papel, por exemplo `BRPETRACNPR6`.

```sh
didi search [texto] [--market M] [--bdi B] [--limit N] [--cursor C] [--group-by G]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--market` | — | Filtro `TPMERC`, por exemplo `010`. |
| `--bdi` | — | Filtro `CODBDI`, por exemplo `02`. |
| `--limit` | `50` | Linhas por página (teto de 500). |
| `--cursor` | — | Continua a partir do cursor impresso na página anterior. |
| `--group-by` | — | Agrega em vez de listar: `codbdi`, `especi` ou `codbdi,especi` (`especi` é a especificação do papel no arquivo da B3, como `ON` ou `PN`). |

```sh
didi search PETR --bdi 02
```

Saída ilustrativa:

```
TICKER  MKT  BDI  NAME       SPEC    ISIN          FIRST       LAST        ROWS
PETR3   010  02   PETROBRAS  ON  N2  BRPETRACNOR9  2020-01-02  2025-06-30  1362
PETR4   010  02   PETROBRAS  PN  N2  BRPETRACNPR6  2020-01-02  2025-06-30  1362
2 of 2 matching · revision 42
```

### `didi query`

Série diária bruta de um ticker, exatamente como veio no arquivo da B3: preços nominais, sem ajuste por proventos, desdobramentos ou inflação.

```sh
didi query <ticker> [--from D] [--to D] [--market M] [--bdi B] [--limit N] [--cursor C] [--all]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--from` | início da série | Primeira data, inclusive. |
| `--to` | fim da série | Última data, inclusive. |
| `--market` | — | Filtro `TPMERC`. |
| `--bdi` | — | Filtro `CODBDI`. |
| `--limit` | `500` | Linhas por página (teto de 5000). |
| `--cursor` | — | Continua a partir do cursor da página anterior. |
| `--all` | desligado | Segue os cursores até esgotar a série. |

`didi query <ticker> --adjusted` equivale a `didi adjusted <ticker>` e aceita as flags daquele comando.

Cada linha traz a moeda (`CUR`) e o fator de cotação (`FACTOR`, o `fatcot` do arquivo): fator `1000` significa que o preço é de um lote de mil unidades. Uma data sem linha significa "sem observação na base", não zero.

```sh
didi query PETR4 --from 2025-06-01 --to 2025-06-30 --bdi 02
```

### `didi adjusted`

Série diária ajustada por eventos corporativos: desdobramentos, grupamentos, bonificações e, no modo padrão, também as distribuições em dinheiro.

```sh
didi adjusted <ticker> [--from D] [--to D] [--mode all|stock] [--strict] [--market M] [--bdi B] [--limit N] [--cursor C] [--all]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--from` | início da série | Primeira data, inclusive. |
| `--to` | fim da série | Última data, inclusive. |
| `--mode` | `all` | `all` aplica eventos em ações e distribuições em dinheiro (o "fechamento ajustado" usual); `stock` aplica só os eventos que mudam a quantidade de ações. |
| `--strict` | desligado | Falha se algum trecho não puder ser ajustado. Sem ela, esses trechos saem marcados como `(n/a)` e são listados no rodapé. |
| `--market` | — | Filtro `TPMERC`. |
| `--bdi` | — | Filtro `CODBDI`. |
| `--limit` | `500` | Linhas por página (teto de 5000). |
| `--cursor` | — | Continua a partir do cursor da página anterior. |
| `--all` | desligado | Segue os cursores até o fim. |
| `--adjusted` | ligado | Existe apenas para que `didi query --adjusted` funcione; não altera nada. |

O rodapé lista os eventos aplicados e os trechos não ajustáveis, com o motivo. A série ajustada depende dos eventos confirmados na base; veja [Eventos corporativos](events.md).

```sh
didi adjusted PETR4 --from 2024-01-01 --all
```

### `didi latest`

Última observação de cada ticker informado.

```sh
didi latest <ticker>... [--market M] [--bdi B]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--market` | — | Filtro `TPMERC`. |
| `--bdi` | — | Filtro `CODBDI`. |

"Última" quer dizer a última **importada**, não a última negociada: confira a coluna `LAST DATE`. Tickers ausentes da base são listados como `not in the base`.

```sh
didi latest PETR4 VALE3 --bdi 02
```

### `didi coverage`

Diz o que a base de cotações contém: instrumentos, observações, intervalo de datas e contagem por período.

```sh
didi coverage [ticker] [--by year|month] [--market M] [--bdi B]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--by` | `year` | Granularidade dos períodos: `year` ou `month`. |
| `--market` | — | Filtro `TPMERC`. |
| `--bdi` | — | Filtro `CODBDI`. |

Com um ticker, mostra também a cobertura de cada série daquele ticker. Consulte a cobertura antes de concluir que um dado "não existe": a base só tem o que foi importado.

```sh
didi coverage PETR4 --by month
```

## Eventos corporativos

`didi events <subcomando>` cuida dos eventos que alteram preço ou quantidade: proventos em dinheiro (dividendos; JCP, os juros sobre capital próprio; rendimentos), desdobramentos, grupamentos e bonificações. A **data-com** (`com`) é o último dia em que quem tem o papel ainda tem direito ao evento; a **data-ex** (`ex`) é o primeiro pregão sem esse direito. O guia [Eventos corporativos](events.md) explica as fontes, os estados e o fluxo de revisão; aqui fica a referência dos subcomandos.

Tipos de evento: `dividendo`, `jcp`, `rendimento`, `provento_dinheiro` (dinheiro cujo tipo a fonte não declarou sem ambiguidade), `desdobramento`, `grupamento`, `bonificacao`. Estados: `proposto`, `confirmado`, `rejeitado`, `cancelado`.

### `didi events update`

Importa os índices de documentos da CVM e os PDFs do "Relatório de Proventos" publicados pelas companhias.

```sh
didi events update [--years A,B] [--no-fetch] [--limit N] [--retry-pending]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--years` | ano corrente e anterior | Anos, separados por vírgula. |
| `--no-fetch` | desligado | Não baixa nada; importa apenas índices e PDFs já em disco. |
| `--limit` | `0` (todos) | Máximo de documentos processados nesta execução. |
| `--retry-pending` | desligado | Reprocessa os documentos que ficaram pendentes (útil depois de uma correção do leitor). |

```sh
didi events update --years 2024,2025
```

### `didi events list`

Lista eventos, por ticker, por ISIN ou todos.

```sh
didi events list [TICKER|ISIN] [--from D] [--to D] [--type T] [--status S] [--all] [--limit N] [--after ID]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--from` | — | Data-com maior ou igual a esta. |
| `--to` | — | Data-com menor ou igual a esta. |
| `--type` | todos | Tipos, separados por vírgula. |
| `--status` | `confirmado` e `proposto` | Estados, separados por vírgula. |
| `--all` | desligado | Inclui rejeitados e cancelados. |
| `--limit` | `200` | Máximo de linhas (teto de 5000). |
| `--after` | — | Somente eventos com id maior que este (paginação). |

Um argumento de 12 caracteres começando por `BR` é tratado como ISIN; qualquer outro, como ticker. Na coluna `EX`, um asterisco (`2025-05-02*`) marca data-ex derivada do calendário de pregões da base, e não informada pela fonte. Valores são brutos, por unidade.

```sh
didi events list PETR4 --from 2024-01-01 --type dividendo,jcp
```

### `didi events pending`

Lista os documentos que o leitor não conseguiu interpretar (`pending`) e os que a fonte não entregou (`unavailable`). Não tem flags; equivale a `didi events docs --pending`.

```sh
didi events pending
```

Proventos declarados apenas nesses documentos não estão na base, o que subestima distribuições e retornos ajustados em torno daquelas datas.

### `didi events docs`

Lista os documentos de origem dos eventos.

```sh
didi events docs [--status S] [--pending] [--limit N]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--status` | todos | `listed`, `imported`, `pending`, `superseded` ou `unavailable`. |
| `--pending` | desligado | Somente pendentes e indisponíveis. |
| `--limit` | `100` | Máximo de linhas. |

```sh
didi events docs --status superseded
```

### `didi events detect`

Roda a passada do detector: procura saltos de preço entre o fechamento de um dia e a abertura do seguinte, registra os novos como propostas de evento em ações (desdobramento, grupamento, bonificação) e reclassifica todas as propostas abertas do detector, gravando tipo, fator e evidência. As propostas ficam no estado `proposto` até você confirmá-las ou rejeitá-las; nenhuma é aplicada antes disso. A mesma passada roda sozinha depois de `import`, de `update` e de todo comando que altera eventos.

```sh
didi events detect [TICKER] [--threshold X] [--tolerance X] [--min-obs N] [--bdi B]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--threshold` | `0.25` | Salto relativo mínimo entre o fechamento e a abertura seguinte. |
| `--tolerance` | `0.04` | Distância relativa máxima entre o salto e uma proporção típica de desdobramento, grupamento ou bonificação. |
| `--min-obs` | `20` | Observações exigidas **antes** do salto. Depois dele nada é exigido: um salto no último pregão da base já vira proposta. |
| `--bdi` | — | Filtro `CODBDI`. |

Sem ticker, examina todos os instrumentos do mercado à vista; a série fracionária (BDI 96) só é examinada quando o papel não tem outra. A coluna `NEW` diz se a proposta é nova ou se o salto já tinha evento proposto, confirmado ou rejeitado: um salto rejeitado não volta. O resumo final conta as propostas abertas por evidência (veja [Eventos corporativos](events.md)).

```sh
didi events detect MGLU3
```

### `didi events confirm`

Confirma um evento proposto, opcionalmente corrigindo tipo, fator ou datas.

```sh
didi events confirm ID --reason "motivo" [--type T] [--factor N/D] [--ex-date D] [--com-date D]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--reason` | — | Motivo; obrigatório. |
| `--type` | o da proposta | Substitui o tipo. |
| `--factor` | o da proposta | `N/D`: quantidade nova = quantidade antiga × N ÷ D. Um desdobramento de 1 para 2 é `2/1`; um grupamento de 10 para 1 é `1/10`. |
| `--ex-date` | a da proposta | Substitui a data-ex. |
| `--com-date` | a da proposta | Substitui a data-com. |

```sh
didi events confirm 918 --reason "fato relevante de 12/09/2024" --factor 1/10
```

### `didi events reject`

Rejeita um evento proposto.

```sh
didi events reject ID --reason "motivo"
```

| Flag | Padrão | Significado |
|---|---|---|
| `--reason` | — | Motivo; obrigatório. |

```sh
didi events reject 919 --reason "salto de preço sem evento societário"
```

### `didi events add`

Registra manualmente um evento confirmado.

```sh
didi events add --isin I --type T --com D (--value V | --factor N/D) [--ex D] [--approval D] [--payment D] --reason "motivo"
```

| Flag | Padrão | Significado |
|---|---|---|
| `--isin` | — | ISIN do papel (`BR...`). |
| `--type` | — | `dividendo`, `jcp`, `rendimento`, `provento_dinheiro`, `desdobramento`, `grupamento` ou `bonificacao`. |
| `--com` | — | Data-com: último dia com direito. |
| `--ex` | pregão seguinte à data-com na base | Data-ex. |
| `--approval` | — | Data de aprovação. |
| `--payment` | — | Data de pagamento. |
| `--value` | — | Valor bruto por unidade (eventos em dinheiro). |
| `--factor` | — | `N/D`: quantidade nova = antiga × N ÷ D (eventos em ações). |
| `--reason` | — | Motivo; obrigatório. |

```sh
didi events add --isin BRPETRACNPR6 --type dividendo --com 2022-05-23 --value 1.25 --payment 2022-06-20 --reason "aviso aos acionistas (valores de exemplo)"
```

### `didi events replace`

Cancela o evento `ID` e registra um evento corrigido no lugar dele. O `ID` vem primeiro; as flags são as mesmas de `events add`.

```sh
didi events replace ID --isin I --type T --com D (--value V | --factor N/D) [--ex D] [--approval D] [--payment D] --reason "motivo"
```

```sh
didi events replace 4021 --isin BRPETRACNPR6 --type jcp --com 2022-05-23 --value 1.25 --reason "tipo corrigido conforme o aviso"
```

### `didi events cancel`

Cancela um evento. Nada é apagado: o evento passa ao estado `cancelado` e deixa de valer para ajustes e estimativas.

```sh
didi events cancel ID --reason "motivo"
```

| Flag | Padrão | Significado |
|---|---|---|
| `--reason` | — | Motivo; obrigatório. |

```sh
didi events cancel 4022 --reason "duplicata da linha 4021 em reapresentação"
```

### `didi events distinct`

Registra que dois eventos confirmados e parecidos são distribuições **distintas**, e não a reapresentação de um mesmo ato. O par passa a contar como revisado e os dois continuam confirmados.

```sh
didi events distinct ID_A ID_B --reason "o que os documentos mostram" [--withdraw]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--reason` | — | O que os documentos mostram; obrigatório. |
| `--withdraw` | desligado | Desfaz um `distinct` anterior deste par; os dois eventos voltam a ser julgados pelas regras. |

```sh
didi events distinct 5120 5133 --reason "dividendo e JCP aprovados na mesma assembleia, valores e naturezas diferentes"
```

### `didi events coverage`

Diz o que a base de eventos contém: contagem por fonte, tipo e estado, documentos por estado, intervalo de datas-com dos eventos confirmados, propostas abertas, eventos cujo ISIN não está na base de cotações, atos reapresentados ainda não resolvidos, pares revisados e as lacunas conhecidas das fontes.

```sh
didi events coverage
```

Não tem flags. Leia as linhas `gap:`: elas dizem o que as fontes não cobrem. Em especial, distribuições de FIIs, BDRs e ETFs não têm fonte automática; para esses papéis, ausência de eventos significa "não importado", não "não pagou".

### `didi events dedup`

Cancela duplicatas exatas entre documentos e linhas substituídas pela reapresentação de um mesmo ato, e lista os pares que as regras não decidem.

```sh
didi events dedup [--dry-run]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--dry-run` | desligado | Informa o que seria cancelado e o que ficaria para revisão, sem alterar a base. |

Cada par deixado para revisão sai em uma linha `review ...`. Você o resolve cancelando um dos eventos (`didi events cancel`) ou declarando os dois distintos (`didi events distinct`).

```sh
didi events dedup --dry-run
```

### `didi events import-csv`

Importa eventos manuais, já confirmados, a partir de um CSV. É o caminho para o que as fontes abertas não cobrem, como rendimentos de FIIs e proventos anteriores a outubro de 2022.

```sh
didi events import-csv ARQUIVO.csv --reason "de onde vêm os números"
```

| Flag | Padrão | Significado |
|---|---|---|
| `--reason` | — | Origem dos números; obrigatório. |

Colunas do arquivo (a primeira linha é o cabeçalho; maiúsculas e minúsculas não importam; separador vírgula ou ponto e vírgula):

| Coluna | Obrigatória | Conteúdo |
|---|---|---|
| `isin` ou `codneg` | uma das duas | ISIN ou ticker do papel. |
| `type` | sim | Tipo do evento. |
| `com_date` | sim | Data-com. |
| `ex_date` | não | Data-ex. |
| `payment_date` | não | Data de pagamento. |
| `approval_date` | não | Data de aprovação. |
| `value` ou `factor` | uma das duas | `value`: valor bruto por unidade (dinheiro). `factor`: `N/D` (eventos em ações). |
| `note` | não | Observação livre. |

O arquivo é validado inteiro antes de gravar: uma linha inválida rejeita o arquivo todo. Reimportar um arquivo idêntico não muda nada (`noop`), e linhas que repetem um evento já confirmado contam como duplicatas.

```sh
didi events import-csv rendimentos-2024.csv --reason "informes mensais do administrador do fundo"
```

Exemplo de arquivo:

```
codneg,type,com_date,payment_date,value,note
HGLG11,rendimento,2024-01-31,2024-02-16,1.10,informe de janeiro (valor de exemplo)
HGLG11,rendimento,2024-02-29,2024-03-14,1.10,informe de fevereiro (valor de exemplo)
```

## Análise

Os comandos desta seção calculam estatísticas derivadas da base. Nenhum deles recomenda compra, venda ou manutenção: eles declaram fatos datados e as premissas usadas ([ADR-0001](../design/adr/0001-recomendacoes.md)). Os conceitos estão em [Indicadores, benchmarks e retorno real](analytics.md) e em [Sinais e triagem](signals-and-screening.md).

### `didi indicators`

Retorno total, CAGR (taxa composta anual), volatilidade anualizada, drawdown máximo (maior queda do pico ao vale), extremos e médias móveis de um ticker.

```sh
didi indicators <ticker> [--from D] [--to D] [--source adjusted|raw] [--mode all|stock] [--rolling] [--windows W] [--vol-window N] [--bdi B] [--market M]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--from` | início da série | Primeira data, inclusive. |
| `--to` | fim da série | Última data, inclusive. |
| `--source` | `adjusted` | `adjusted` (série ajustada por eventos) ou `raw` (preços nominais). |
| `--mode` | `all` | Modo do ajuste quando a fonte é `adjusted`: `all` ou `stock`. |
| `--rolling` | desligado | Imprime também as linhas diárias: retorno, acumulado, drawdown, volatilidade móvel e médias simples (SMA) e exponenciais (EMA). |
| `--windows` | `21,50,200` | Janelas das médias móveis, em pregões. |
| `--vol-window` | `21` | Janela da volatilidade móvel, em pregões. |
| `--bdi` | — | Filtro `CODBDI`; obrigatório quando o ticker tem mais de uma série. |
| `--market` | — | Filtro `TPMERC`. |

A linha `covered` mostra o trecho efetivamente usado, que pode ser menor que a janela pedida. Quando um trecho anterior da janela não pôde ser ajustado e ficou de fora, aparece `CLIPPED:` com o motivo. `--csv` exige `--rolling` (o resumo é um registro único; para ele, use `--json`).

```sh
didi indicators PETR4 --from 2024-01-01 --bdi 02
```

Saída ilustrativa:

```
PETR4/010/02  PETROBRAS · source adjusted (mode all, 6 event(s)) · revision 42
covered       2024-01-02 → 2025-06-30 · 372 observations
price         28.412300 → 31.870000
total return  +12.17%   CAGR +8.01% a.a.
volatility    27.40% a.a. (daily log returns × √252)
max drawdown  -18.25% (2024-02-19 → 2024-06-12)
high / low    34.110000 (2025-02-20) / 26.030000 (2024-06-12)
best / worst  +5.10% (2024-11-22) / -9.80% (2024-03-08)
derived statistics; not net total return — see --json notes
```

### `didi signals`

Condições factuais e datadas de um ticker: distância das médias móveis e dos extremos de 52 semanas, retornos por janela, volatilidade, drawdown, proventos dos últimos 12 meses.

```sh
didi signals <ticker> [--bdi B] [--market M]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--bdi` | — | Filtro `CODBDI`; obrigatório quando o ticker tem mais de uma série. |
| `--market` | — | Filtro `TPMERC`. |

Cada sinal sai com valor, janela, fonte e detalhe. Os que não puderam ser calculados aparecem em `unavailable:` com o motivo.

```sh
didi signals VALE3 --bdi 02
```

### `didi screen`

Lista os instrumentos cujos sinais satisfazem os critérios que **você** informar. Não existem listas prontas nem critérios embutidos ([PRD-F12](../design/PRD-F12-TRIAGEM.md), regra 2-A do ADR-0001).

```sh
didi screen [--where 'SINAL OP NÚMERO']... [--order SINAL:asc|desc] [--limit N] [--cursor C] [--bdi B] [--market M] [--tickers A,B,C] [--max-stale-days N]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--where` | nenhum | Critério `SINAL OP NÚMERO`, com `OP` entre `>=`, `<=`, `>`, `<`, `=`. Pode ser repetida; os critérios são unidos por E. |
| `--order` | alfabética por ticker | Ordena por um único sinal, com direção explícita: `SINAL:asc` ou `SINAL:desc`. |
| `--limit` | `25` | Linhas por página (máximo 100). |
| `--cursor` | — | Continua a partir de uma página anterior. |
| `--bdi` | `02` (lote padrão); qualquer um quando `--tickers` é dado | `CODBDI` do universo. |
| `--market` | `010` (mercado à vista) | `TPMERC` do universo. |
| `--tickers` | — | Restringe o universo a estes tickers, separados por vírgula. |
| `--max-stale-days` | `5` | Descarta instrumentos cuja última observação está a mais de N dias úteis do último pregão da base. |

Sinais aceitos em `--where` e `--order`: `last_close`, `days_since_last_observation`, `median_volume_21d`, `distance_from_52w_high`, `distance_from_52w_low`, `at_52w_high`, `at_52w_low`, `return_21d`, `return_63d`, `return_126d`, `return_252d`, `return_ytd`, `distance_from_sma_21`, `distance_from_sma_50`, `distance_from_sma_200`, `realized_volatility_21d`, `realized_volatility_63d`, `drawdown_from_peak`, `trailing_distributions_12m`, `distributions_count_12m`, `trailing_yield_12m`.

Razões são frações: `0.06` é 6%. Cada critério compara um sinal com um número; não há fórmulas nem comparação entre sinais. A saída declara o universo examinado, quantos instrumentos satisfazem os critérios e quantos não puderam ser avaliados (e por quê) — estes não entram nem como "passou" nem como "falhou".

No exemplo abaixo, os limites são apenas ilustração de um critério escolhido por quem consulta:

```sh
didi screen --where 'median_volume_21d>=1000000' --where 'trailing_yield_12m>=0.06' --order trailing_yield_12m:desc --limit 20
```

### `didi compare`

Compara um ativo com um benchmark nas datas em comum: retornos, excesso, beta e correlação.

```sh
didi compare <ticker> [--benchmark B] [--from D] [--to D] [--source adjusted|raw] [--bdi B] [--market M]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--benchmark` | `BOVA11` | `CDI`, `SELIC` ou um ticker presente na base. ETFs servem de aproximação de índices: `BOVA11` ≈ Ibovespa; também `SMAL11`, `IVVB11`. |
| `--from` | início comum | Primeira data, inclusive. |
| `--to` | fim comum | Última data, inclusive. |
| `--source` | `adjusted` | Lado do ativo: `adjusted` ou `raw`. |
| `--bdi` | — | Filtro `CODBDI` do ativo. |
| `--market` | — | Filtro `TPMERC` do ativo. |

`CDI` e `SELIC` exigem as séries do Banco Central na base (`didi rates update`); um ticker como benchmark exige as cotações dele importadas.

```sh
didi compare ITUB4 --benchmark CDI --from 2023-01-01
```

### `didi rates`

Séries de referência do Banco Central (CDI, SELIC, IPCA), usadas em comparações e no retorno real.

```sh
didi rates update [--series S]
didi rates coverage
```

| Subcomando | Flag | Padrão | Significado |
|---|---|---|---|
| `update` | `--series` | `CDI,IPCA` | Séries a buscar, separadas por vírgula: `CDI`, `SELIC`, `IPCA`. |
| `coverage` | — | — | Lista as séries presentes na base, com primeira e última data e número de pontos. Não tem flags. |

A atualização é incremental e pode ser repetida sem efeito colateral.

```sh
didi rates update --series CDI,SELIC,IPCA
```

### `didi real`

Retorno nominal de um ticker contra o retorno deflacionado pelo IPCA, em meses inteiros.

```sh
didi real <ticker> [--from D] [--to D] [--source adjusted|raw] [--series S] [--bdi B] [--market M]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--from` | início da série | Primeira data, inclusive. |
| `--to` | fim da série | Última data, inclusive. |
| `--source` | `adjusted` | Lado nominal: `adjusted` ou `raw`. |
| `--series` | `IPCA` | Série deflatora. |
| `--bdi` | — | Filtro `CODBDI`. |
| `--market` | — | Filtro `TPMERC`. |

A janela é recortada ao último mês de inflação publicado na base; quando isso acontece, a linha `CLIPPED:` diz por quê. O cálculo é `real = (1 + nominal) ÷ (1 + inflação) − 1`, bruto, sem imposto e sem reinvestimento.

```sh
didi real PETR4 --from 2021-01-01 --to 2024-12-31
```

## Carteira

`didi portfolio <subcomando>` mantém os movimentos que **você** registrou e deriva deles posições, custo médio, caixa, proventos e desempenho. Não é dado de corretora e não é apuração de imposto ([ADR-0002](../design/adr/0002-carteira-custo-caixa-imposto.md)). O guia [Carteira](portfolio.md) explica o modelo; aqui fica a referência.

Os subcomandos `add`, `import`, `movements`, `positions`, `statement`, `income`, `performance`, `sales` e `classes` aceitam `--portfolio NOME`. Sem ela, vale a carteira `principal`, criada no primeiro uso. Os subcomandos `create`, `list`, `cancel` e `class` não têm essa flag.

### `didi portfolio create`

Cria uma carteira com nome.

```sh
didi portfolio create NOME [--desc D]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--desc` | — | Descrição. |

```sh
didi portfolio create previdencia --desc "longo prazo"
```

### `didi portfolio list`

Lista as carteiras com contagem de movimentos e datas do primeiro e do último. Não tem flags.

```sh
didi portfolio list
```

### `didi portfolio add`

Registra um movimento. A forma dos argumentos depende do tipo:

```sh
didi portfolio add compra|venda|subscricao TICKER QTD @ PREÇO --date D [flags]
didi portfolio add transferencia_entrada TICKER QTD --value CUSTO --date D [flags]
didi portfolio add transferencia_saida TICKER QTD --date D [flags]
didi portfolio add venda_fracao TICKER --event ID --value V --date D [flags]
didi portfolio add provento_recebido TICKER --value V --date D [flags]
didi portfolio add aporte|retirada VALOR --date D [flags]
```

| Tipo | O que registra |
|---|---|
| `compra`, `venda`, `subscricao` | Negócio com quantidade e preço. O `@` é opcional. |
| `transferencia_entrada` | Entrada de custódia, com o custo de aquisição em `--value`. |
| `transferencia_saida` | Saída de custódia. |
| `venda_fracao` | Valor recebido no leilão da fração deixada pelo evento em ações `--event`. |
| `provento_recebido` | O que de fato foi creditado; substitui a estimativa daquela data. |
| `aporte`, `retirada` | Entrada ou saída explícita de dinheiro. |

| Flag | Padrão | Significado |
|---|---|---|
| `--date` | — | Data do negócio; obrigatória. |
| `--fees` | — | Corretagem e emolumentos, como informados. Quando ausentes, ficam marcados como não informados; nunca são estimados. |
| `--value` | — | Valor em dinheiro (`aporte`, `retirada`, `provento_recebido`, `venda_fracao`) ou custo (`transferencia_entrada`). |
| `--isin` | — | ISIN no lugar do ticker. |
| `--event` | — | Id do evento em ações (`venda_fracao`). |
| `--account` | — | Corretora ou conta. |
| `--note` | — | Observação livre. |
| `--reason` | — | Nota de auditoria. |
| `--portfolio` | `principal` | Nome da carteira. |

Números aceitam ponto ou vírgula decimal. O livro inteiro é recalculado a cada registro: um movimento que o tornaria inconsistente (por exemplo, venda acima da posição) é recusado e nada é gravado. Compras sem saldo em caixa geram um aporte **implícito**, declarado nas saídas.

```sh
didi portfolio add compra PETR4 100 @ 36.50 --date 2024-03-05 --fees 4.90
```

### `didi portfolio cancel`

Cancela um movimento. Nada é apagado: o livro é recalculado sem ele.

```sh
didi portfolio cancel ID --reason "motivo"
```

| Flag | Padrão | Significado |
|---|---|---|
| `--reason` | — | Motivo; obrigatório. |

```sh
didi portfolio cancel 17 --reason "lançado em duplicidade"
```

### `didi portfolio import`

Importa movimentos de um arquivo.

```sh
didi portfolio import ARQUIVO [--format didi|b3] [--with-trades] [--portfolio P] [--reason R]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--format` | `didi` | `didi`: CSV com as colunas `date,type,isin\|codneg,quantity,price,fees,value,account,note,event_id`. `b3`: extrato da Área do Investidor da B3 (xlsx ou csv), de Negociação ou de Movimentação; o tipo é reconhecido pelo cabeçalho. |
| `--with-trades` | desligado | Extrato de Movimentação: registra as linhas "Transferência - Liquidação" como `compra`/`venda` na data de liquidação. |
| `--reason` | — | De onde vem o arquivo (trilha de auditoria). |
| `--portfolio` | `principal` | Nome da carteira. |

No formato `b3`, o extrato de Negociação vira compras e vendas (sem taxas, que o extrato não traz). O extrato de Movimentação vira proventos recebidos, transferências de saída e leilões de fração; eventos em ações e liquidações são conferidos contra a base, e não gravados. A saída lista as linhas ignoradas (`skipped:`), as conciliadas (`reconciled:`) e os avisos. Reimportar o mesmo arquivo não duplica nada.

```sh
didi portfolio import negociacao-2024.xlsx --format b3 --reason "extrato da Área do Investidor"
```

### `didi portfolio movements`

Lista os movimentos como foram registrados.

```sh
didi portfolio movements [--from D] [--to D] [--all] [--portfolio P]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--from` | — | Primeira data. |
| `--to` | — | Última data. |
| `--all` | desligado | Inclui os cancelados. |
| `--portfolio` | `principal` | Nome da carteira. |

```sh
didi portfolio movements --from 2024-01-01
```

### `didi portfolio positions`

Posições, custo médio, valor de mercado, caixa e fluxos em uma data.

```sh
didi portfolio positions [--at D] [--portfolio P]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--at` | última observação da base | Data de referência. |
| `--portfolio` | `principal` | Nome da carteira. |

O custo médio é o da carteira, não necessariamente o fiscal. O rodapé separa proventos estimados e registrados, aportes implícitos e eventos aplicados, e lista avisos (cotação defasada, taxas não informadas).

```sh
didi --csv --locale br portfolio positions --at 2024-12-30
```

### `didi portfolio statement`

Extrato cronológico: movimentos, eventos aplicados, proventos e fluxos, com o saldo de caixa corrente.

```sh
didi portfolio statement [--from D] [--to D] [--portfolio P]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--from` | — | Primeira data. |
| `--to` | última observação da base | Última data. |
| `--portfolio` | `principal` | Nome da carteira. |

Linhas marcadas `[implicit]` são aportes implícitos; `[estimated]` são proventos estimados.

```sh
didi portfolio statement --from 2024-01-01 --to 2024-12-31
```

### `didi portfolio income`

Proventos da carteira: os estimados (eventos confirmados × posição na data-com) e os registrados, com bruto, IRRF (imposto retido na fonte) e líquido.

```sh
didi portfolio income [--from D] [--to D] [--by month|type|isin] [--portfolio P]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--from` | — | Primeira data de crédito. |
| `--to` | última observação da base | Última data de crédito. |
| `--by` | sem agrupamento | Agrupa por `month`, `type` ou `isin`. |
| `--portfolio` | `principal` | Nome da carteira. |

A coluna `STATUS` distingue `estimated`, `recorded` e `superseded` (estimativa substituída por um `provento_recebido`). Dividendos e rendimentos saem brutos; apenas o JCP tem IRRF descontado.

```sh
didi portfolio income --from 2024-01-01 --by month
```

### `didi portfolio performance`

Desempenho da carteira: TWR (retorno ponderado pelo tempo, que neutraliza aportes e retiradas), MWR (retorno ponderado pelo dinheiro, uma taxa anual do tipo XIRR), CAGR, volatilidade, drawdown e os componentes do resultado.

```sh
didi portfolio performance [--from D] [--to D] [--benchmark B] [--real] [--rolling] [--cash-mode implicit|none] [--portfolio P]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--from` | primeiro movimento | Primeira data. |
| `--to` | última observação da base | Última data. |
| `--benchmark` | nenhum | `CDI`, `SELIC` ou um ticker da base (`BOVA11` ≈ Ibovespa). |
| `--real` | desligado | Deflaciona o TWR pelo IPCA (meses inteiros). |
| `--rolling` | desligado | Imprime as linhas diárias: valor, fluxo, retorno, índice, drawdown. |
| `--cash-mode` | `implicit` | `implicit`: mede posições + caixa, com os aportes implícitos como fluxos. `none`: mede só os ativos. |
| `--portfolio` | `principal` | Nome da carteira. |

O caixa rende 0%. `--csv` exige `--rolling`.

```sh
didi portfolio performance --from 2024-01-01 --benchmark CDI --real
```

### `didi portfolio sales`

Vendas de um período, por mês e por classe de ativo, com o resultado realizado. É insumo para o seu próprio trabalho fiscal, não uma apuração de imposto.

```sh
didi portfolio sales [--year A | --from D --to D] [--portfolio P]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--year` | — | Ano-calendário (alternativa a `--from`/`--to`). |
| `--from` | — | Primeira data de negócio. |
| `--to` | última observação da base | Última data de negócio. |
| `--portfolio` | `principal` | Nome da carteira. |

Na saída, `*` depois da classe indica classe fixada por você, e `?` depois das taxas indica taxas não informadas.

```sh
didi portfolio sales --year 2024
```

### `didi portfolio classes`

Mostra a classe de ativo de cada ISIN do livro e como ela foi decidida: pela regra (histórico de `especi` e BDI do papel) ou por uma correção sua.

```sh
didi portfolio classes [--portfolio P]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--portfolio` | `principal` | Nome da carteira. |

A classe `cota` significa que a base não consegue distinguir o tipo de cota; fixe-a com `didi portfolio class`.

```sh
didi portfolio classes
```

### `didi portfolio class`

Mostra, fixa ou desfaz a classe de um instrumento.

```sh
didi portfolio class TICKER|ISIN [CLASSE] [--note N] [--unset]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--note` | — | Motivo; fica guardado com a correção. |
| `--unset` | desligado | Remove a correção e volta à classe dada pela regra. |

Sem `CLASSE`, apenas mostra. Classes aceitas: `acao`, `unit`, `bdr`, `fii`, `fiagro`, `etf`, `cota`, `direito`, `recibo`, `bonus`, `desconhecida`.

```sh
didi portfolio class HGLG11 fii --note "fundo imobiliário, conforme regulamento"
```

## Servidores

### `didi serve`

Sobe a API JSON somente leitura em `http://127.0.0.1:8777/v1`. Rotas e parâmetros estão em [API HTTP](http-api.md).

```sh
didi serve [--addr ENDEREÇO] [--allow-remote] [--no-portfolio]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--addr` | `127.0.0.1:8777` | Endereço de escuta. |
| `--allow-remote` | desligado | Permite um endereço que não seja de loopback. A API **não tem autenticação**. |
| `--no-portfolio` | desligado | Não expõe as rotas da carteira. |

Com `--allow-remote` e sem `--no-portfolio`, o servidor avisa que a sua carteira ficará acessível a quem alcançar o endereço.

```sh
didi serve --no-portfolio
```

### `didi mcp`

Serve o servidor MCP (Model Context Protocol) pela entrada e saída padrão, para clientes como assistentes de IA. Ferramentas e configuração estão em [Servidor MCP](mcp.md).

```sh
didi mcp [--no-portfolio]
```

| Flag | Padrão | Significado |
|---|---|---|
| `--no-portfolio` | desligado | Não expõe as ferramentas da carteira. |

```sh
didi mcp --no-portfolio
```

## Versão

### `didi version`

Imprime a versão e termina. Não abre o diretório de dados.

```sh
didi version
```

## Veja também

- [Primeiros passos](getting-started.md)
- [Conceitos](concepts.md)
- [Eventos corporativos](events.md)
- [Carteira](portfolio.md)
- [API HTTP](http-api.md)
