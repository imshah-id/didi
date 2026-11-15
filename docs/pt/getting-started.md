# Primeiros passos

**Idioma:** Português · [English](../en/getting-started.md)

Este guia leva você do zero a uma base funcionando: instalar o Didi, importar o
primeiro arquivo de cotações da B3, fazer as primeiras consultas, manter a base
atualizada e carregar eventos corporativos e taxas de referência. É para quem
nunca usou o Didi e quer chegar a uma série ajustada e a um conjunto de
indicadores em poucos minutos.

## Requisitos

- **Go 1.27.2 ou mais novo** (a versão declarada no `go.mod` do projeto).
- **Nenhum compilador C.** O Didi é Go puro, sem CGO; o banco é SQLite em um
  único arquivo, acessado por um driver escrito em Go.
- Acesso à internet só para baixar arquivos: o Didi consulta apenas a base
  local. O repositório não traz dados da B3; você importa os seus.

## Instalação

```sh
go install github.com/phbpx/didi/cmd/didi@latest
```

Ou, a partir de um clone do repositório:

```sh
git clone https://github.com/phbpx/didi.git
cd didi
go build -o didi ./cmd/didi
```

Confira:

```sh
didi version
didi -h
```

`didi -h` lista os comandos; `didi <comando> -h` mostra as flags de cada um.

## Onde ficam os dados

Tudo o que o Didi guarda fica em um único diretório de dados, escolhido nesta
ordem:

1. `--data DIR`, se você passar a flag;
2. a variável de ambiente `$DIDI_HOME`, se estiver definida;
3. `~/.didi`.

O diretório é criado no primeiro uso. Dentro dele:

| Caminho | Conteúdo |
| --- | --- |
| `didi.db` | A base SQLite: cotações, instrumentos, cargas, conflitos, eventos, séries de referência e carteira. |
| `originals/` | Cópia de cada arquivo importado, para que toda cotação possa ser rastreada até a origem. |
| `incoming/` | Pasta de entrada lida por `didi update`; os downloads automáticos também caem aqui. |

`--data`, `--json`, `--csv` e `--locale` são **flags globais**: vêm antes do
nome do comando.

```sh
didi --data /tmp/base-de-teste status
```

## Importar o primeiro arquivo

O Didi lê os arquivos **COTAHIST**, as séries históricas de cotações que a B3
publica. Baixe um deles manualmente em b3.com.br (página de cotações
históricas). Há três tipos:

| Tipo | Nome do arquivo | Conteúdo |
| --- | --- | --- |
| Anual | `COTAHIST_A2024.ZIP` | Todos os pregões de um ano. |
| Mensal | `COTAHIST_M032026.ZIP` | Todos os pregões de um mês (mês e ano). |
| Diário | `COTAHIST_D02032026.ZIP` | Um pregão (dia, mês e ano). |

Para começar, um anual é o mais prático. Importe o ZIP como veio (não é preciso
extrair; arquivos TXT também são aceitos):

```sh
didi import ~/Downloads/COTAHIST_A2024.ZIP
```

Saída ilustrativa:

```
ok   COTAHIST_A2024.ZIP (COTAHIST.2024, generated 2024-12-30) #1 in 9.8s
     records 3400000 · accepted 1700000 · duplicated 0 · conflicted 0 · out of scope 1700000 · revision 1
```

| Contador | Significado |
| --- | --- |
| `records` | Registros de cotação lidos do arquivo. |
| `accepted` | Observações novas gravadas na base. |
| `duplicated` | Observações que já existiam com valores idênticos. |
| `conflicted` | Observações que já existiam com valores **diferentes**: o dado existente é mantido e o conflito fica registrado (veja [Solução de problemas](troubleshooting.md#conflitos-na-importação)). |
| `out of scope` | Registros de mercados que o Didi não guarda (só o mercado à vista entra). |
| `revision` | A revisão da base depois da carga. |

Os quatro contadores somam sempre o total de registros. Você pode passar vários
arquivos de uma vez; importar de novo o mesmo arquivo não altera nada (a carga
aparece como `noop`). Por padrão o arquivo é copiado para `originals/`;
`--no-keep` dispensa a cópia.

## Conferir o estado da base

```sh
didi status
```

Saída ilustrativa:

```
data dir      /home/voce/.didi
revision      1
coverage      2024-01-02 → 2024-12-30 · 2500 instruments · 1700000 observations
freshness     last trading day in base is 12 weekday(s) before today (2025-01-15)
imports       1 (0 failed), last completed 2025-01-15T10:02:11Z
conflicts     0 open
hint: didi update --download
portfolio     no movements (didi portfolio add ...)
```

A linha `freshness` diz quantos dias úteis separam o último pregão da base do
dia de hoje. A contagem é de dias de semana e inclui feriados; por isso um
valor pequeno nem sempre indica falta de dados.

## Primeiras consultas

Encontre um instrumento por ticker, nome ou ISIN (o código internacional do
papel):

```sh
didi search petr
didi search petr --bdi 02        # só o lote-padrão
didi search --group-by codbdi    # quantos instrumentos por código BDI
```

Leia a série diária de um ticker:

```sh
didi query PETR4 --from 2024-01-01 --to 2024-03-31
```

Saída ilustrativa:

```
DATE        TICKER  BDI  CUR  FACTOR  OPEN   HIGH   LOW    CLOSE  TRADES  QTY       VOLUME
2024-01-02  PETR4   02   R$   1       37.10  37.90  37.05  37.78  41000   28000000  1050000000.00
2024-01-03  PETR4   02   R$   1       37.80  38.95  37.70  38.90  52000   49000000  1890000000.00
...
62 rows · revision 1 · prices are nominal/unadjusted
```

A série vem em páginas de 500 linhas; quando há mais, a saída traz uma linha
`more: --cursor ...`. Use `--all` para percorrer tudo de uma vez. As colunas
`CUR` (moeda) e `FACTOR` (fator de cotação) valem por linha: veja
[Conceitos](concepts.md).

A última observação de um ou mais tickers:

```sh
didi latest PETR4 VALE3
```

"Última" é a última **importada**, não a última negociada: a própria saída
repete esse aviso.

O que a base contém, no todo ou para um ticker:

```sh
didi coverage
didi coverage PETR4 --by month
```

## Manter a base atualizada

Há dois caminhos.

**Manual.** Baixe os arquivos novos, coloque-os em `~/.didi/incoming` e rode:

```sh
didi update
```

O comando importa todo `COTAHIST*.ZIP` ou `COTAHIST*.TXT` da pasta que ainda
não esteja na base (a comparação é pelo conteúdo do arquivo, não pelo nome).
Para ler de outra pasta, passe-a como argumento: `didi update ~/Downloads`.

**Com download.** Com `--download`, antes de importar o Didi busca na B3 o
arquivo diário de cada dia útil desde a última observação:

```sh
didi update --download
```

Antes de usar, saiba que:

- O download é **opcional**: nada é baixado sem a flag.
- As requisições são sequenciais, com pausa entre elas e `User-Agent`
  identificado. A B3 restringe coleta automatizada na página de cotações
  históricas; o uso previsto é pessoal, equivalente a baixar os arquivos à mão.
- Dia útil sem arquivo (feriado, ou arquivo ainda não publicado) aparece como
  `not available`, não como erro. Os dias sem observação nos cerca de dez dias
  anteriores ao último pregão também são verificados de novo, para apanhar
  arquivos publicados com atraso.
- Se faltarem mais de 30 dias úteis, o comando recusa e sugere importar um
  arquivo mensal ou anual. O limite muda com `--max-days`; o início da janela,
  com `--from AAAA-MM-DD`.

Saída ilustrativa:

```
window: 3 weekday(s) after 2026-03-02 · downloaded 2 · not available 1 (COTAHIST_D05032026.ZIP)
ok   COTAHIST_D03032026.ZIP (COTAHIST.2026, generated 2026-03-03) #8 in 210ms
     records 9000 · accepted 4600 · duplicated 0 · conflicted 0 · out of scope 4400 · revision 8
ok   COTAHIST_D04032026.ZIP (COTAHIST.2026, generated 2026-03-04) #9 in 205ms
     records 9100 · accepted 4650 · duplicated 0 · conflicted 0 · out of scope 4450 · revision 9
accepted 9250 · conflicted 0 · failed 0 · base revision 9
```

## Carregar eventos corporativos e taxas

As cotações do COTAHIST são nominais. Para ter séries ajustadas por proventos e
desdobramentos, e para comparar com CDI ou inflação, carregue mais duas fontes.

**Eventos corporativos**, do Portal de Dados Abertos da CVM (a Comissão de
Valores Mobiliários):

```sh
didi events update
```

O comando baixa os índices de documentos do ano atual e do anterior, lê os
relatórios de proventos novos e grava os eventos. `--years 2023,2024` escolhe
outros anos. Em seguida:

```sh
didi events list PETR4     # eventos confirmados e propostos do ticker
didi events coverage       # o que a base de eventos tem e as lacunas conhecidas
```

A fonte automática cobre proventos em dinheiro de companhias desde outubro de
2022. Fundos imobiliários, BDRs e ETFs não têm fonte automática, e
desdobramentos e grupamentos dependem de confirmação manual: o guia de
[Eventos](events.md) explica cada caso.

**Taxas de referência**, do Banco Central:

```sh
didi rates update                       # CDI e IPCA
didi rates update --series CDI,SELIC,IPCA
didi rates coverage
```

**Tudo de uma vez.** `didi update` aceita `--events` e `--rates` para fazer as
três atualizações em um comando:

```sh
didi update --download --events --rates
```

Com `--events`, os documentos da CVM só são baixados quando `--download` também
está presente; sem ele, o comando processa apenas o que já estiver em disco.
`--rates` atualiza CDI e IPCA.

## Primeira série ajustada e indicadores

Com eventos carregados, peça a série ajustada:

```sh
didi adjusted PETR4 --from 2024-01-01
```

Saída ilustrativa:

```
DATE        TICKER  CLOSE  FACTOR        ADJ CLOSE  ADJ OPEN   ADJ HIGH   ADJ LOW    QTY       ADJ QTY
2024-01-02  PETR4   37.78  0.8500000000  32.113000  31.535000  32.215000  31.492500  28000000  28000000
...
250 rows · mode all · revision 12 · 6 event(s) applied
  event #101 provento_dinheiro BRPETRACNPR6 ex 2024-04-26 value 1.04000000000 factor -
```

A coluna `CLOSE` é o preço negociado; `ADJ CLOSE` é o preço ajustado para trás
pelos eventos listados no rodapé. `--mode stock` aplica só os eventos que mudam
a quantidade de ações (desdobramento, grupamento, bonificação), deixando os
proventos em dinheiro de fora. `didi query PETR4 --adjusted` é o mesmo comando.

Indicadores derivados da série (ajustada, por padrão):

```sh
didi indicators PETR4 --from 2023-01-01
```

Saída ilustrativa:

```
PETR4/010/02  PETROBRAS · source adjusted (mode all, 9 event(s)) · revision 12
covered       2023-01-02 → 2024-12-30 · 497 observations
price         18.500000 → 36.200000
total return  +95.68%   CAGR +40.10% a.a.
volatility    28.40% a.a. (daily log returns × √252)
max drawdown  -17.30% (2023-03-06 → 2023-03-23)
high / low    38.900000 (2024-02-19) / 17.900000 (2023-01-04)
best / worst  +6.10% (2023-05-17) / -7.80% (2024-03-08)
derived statistics; not net total return — see --json notes
```

Os números acima são inventados. Indicadores são estatísticas calculadas na
hora, não dados da fonte; `--source raw` usa a série nominal e `--rolling`
imprime as linhas diárias com médias móveis. O guia de
[Indicadores e benchmarks](analytics.md) descreve cada medida.

## Conectar um assistente (MCP)

`didi mcp` serve a base, somente para leitura, a assistentes que falam MCP
(Model Context Protocol), por stdio. No Claude Code:

```sh
claude mcp add didi -- /caminho/para/didi mcp
```

No Claude Desktop, em `claude_desktop_config.json`:

```json
{
  "mcpServers": {
    "didi": { "command": "/caminho/para/didi", "args": ["mcp"] }
  }
}
```

As tools de carteira vêm ligadas por padrão; `didi mcp --no-portfolio` as
esconde. Lista de tools, parâmetros e avisos em [MCP](mcp.md).

## Formatos de saída

| Flag | Efeito | Onde vale |
| --- | --- | --- |
| `--json` | Saída estruturada, com revisão e notas. | Todos os comandos. |
| `--csv` | CSV. | `query`, `adjusted`, `latest`, `events list`, `indicators --rolling`, `signals`, `screen`; na carteira, `positions`, `statement`, `income`, `sales`, `classes` e `performance --rolling`. |
| `--locale br` | CSV com `;` como separador e vírgula decimal, que o Excel e o Google Planilhas em português abrem direto. O padrão é `en` (vírgula e ponto). | Junto com `--csv`. |

Como são flags globais, vêm antes do comando:

```sh
didi --json latest PETR4
didi --csv --locale br adjusted PETR4 --from 2024-01-01 --all > petr4.csv
```

## Próximos passos

- [Conceitos e semântica](concepts.md): o que os números significam e o que
  eles não dizem. Leia antes de tirar conclusões de uma série.
- [Referência da CLI](cli.md): todos os comandos e flags.
- [Eventos corporativos](events.md): fontes, lacunas, detecção de
  desdobramentos, lançamentos manuais.
- [Indicadores, benchmarks e retorno real](analytics.md) e
  [Sinais e triagem](signals-and-screening.md).
- [Carteira](portfolio.md): registrar movimentações e derivar posição,
  proventos e rentabilidade.
- [MCP](mcp.md), [API HTTP](http-api.md) e [Pacote Go](go-package.md): as
  outras portas de acesso.
- [Cópia e restauração](backup.md): como guardar a base.

## Veja também

- [Solução de problemas e perguntas frequentes](troubleshooting.md)
- [Fontes de dados](data-sources.md)
- [Arquitetura](architecture.md)
- [PRD do projeto](../design/PRD.md)
