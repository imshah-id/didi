# Didi

Base local de séries históricas da B3 (arquivos COTAHIST) com CLI de
administração e servidor MCP somente-leitura para assistentes.

- Documentos: [PRD](docs/PRD.md) · [Roadmap](docs/ROADMAP.md) · [Backup](docs/BACKUP.md)
- Linguagem: Go, sem CGO. Banco: SQLite em arquivo único.
- Dados: tudo fica em `~/.didi` (ou `$DIDI_HOME`, ou `--data DIR`).

## Instalação

```sh
go install github.com/phbpx/didi/cmd/didi@latest
# ou, no clone:
go build -o didi ./cmd/didi
```

## Uso

```sh
# 1. Baixe manualmente um COTAHIST (diário, mensal ou anual) em b3.com.br
# 2. Importe (TXT ou ZIP; o ZIP não precisa ser extraído)
didi import ~/Downloads/COTAHIST_A2024.ZIP ~/Downloads/COTAHIST_D02032026.ZIP

didi imports                       # histórico de cargas, contagens, revisão
didi coverage [PETR4] [--by month] # o que a base tem
didi search petr [--bdi 02]        # instrumentos por ticker, nome ou ISIN
didi query PETR4 --from 2024-01-01 --to 2024-03-31 [--all]
didi latest PETR4 VALE3

didi conflicts [--import 7]        # mesma observação, valores diferentes
didi resolve --import 7 --accept-incoming --reason "B3 republicou o anual"
```

Todos os comandos aceitam `--json`.

### Garantias de carga

- **Atômica**: uma carga que falha no meio não deixa nada na base.
- **Idempotente**: o mesmo arquivo (por SHA-256) é um `noop`; o mesmo conteúdo
  em arquivo diferente é contado como duplicado.
- **Conflito explícito**: valores diferentes para a mesma observação são
  registrados em `conflicts` e o dado existente é mantido até `didi resolve`.
- **Proveniência**: cada cotação aponta para a carga e a linha de origem; o
  arquivo original é copiado para `<data>/originals/`.
- **Revisão**: um contador incrementado a cada carga que altera dados; toda
  resposta informa a revisão, e cursores de paginação são presos a ela.

### Particularidades da fonte já tratadas

- `TOTREG` do trailer: nos anuais 2025+ conta só registros `01`; nos anuais
  anteriores e nos diários conta todas as linhas. Ambos são aceitos.
- Linhas isoladas em UTF-8 dentro de um arquivo Latin-1 (visto em `A2026`)
  são transcodificadas quando têm exatamente 245 caracteres.
- O anual do ano corrente (`A2026`) existe e é atualizado; mensais e diários
  do mesmo ano viram duplicatas ao serem importados por cima.

### Desempenho de referência (Apple Silicon, 08/11/2026)

Anual de ~3,4 M registros: ~10 s, ~44 MB de RSS. Seis anuais + dez mensais +
quatro diários → 1.855.069 observações, 224 MB de SQLite. Série de cinco anos
de um ticker em ~10 ms.

### Escopo do MVP

Somente mercado à vista (`TPMERC = 010`), todos os códigos BDI (ações, units,
FIIs, ETFs, BDRs, fracionário). Outros mercados são contados como "fora do
escopo" e não persistidos.

## MCP

O servidor fala stdio e expõe cinco tools somente-leitura:
`search_instruments`, `get_price_history`, `get_latest_quotes`,
`get_coverage`, `list_imports`.

**Claude Code**

```sh
claude mcp add didi -- /caminho/para/didi mcp
```

**Claude Desktop** (`claude_desktop_config.json`)

```json
{
  "mcpServers": {
    "didi": { "command": "/caminho/para/didi", "args": ["mcp"] }
  }
}
```

As descrições das tools carregam os avisos semânticos: preços **nominais, não
ajustados** por proventos/desdobramentos/inflação; moeda (`currency`) e fator
de cotação (`fatcot`) por linha; ausência de linha ≠ zero; "última cotação" =
última **importada**, não última negociada.

## Backup

```sh
didi backup /caminho/para/diretorio/vazio   # VACUUM INTO + cópia dos originais
didi --data /caminho/para/diretorio/vazio coverage   # a cópia é uma base válida
```

Detalhes e restauração em [docs/BACKUP.md](docs/BACKUP.md).

## Desenvolvimento

```sh
go test ./...
DIDI_SAMPLE=~/Downloads/COTAHIST_D02032026.ZIP go test ./internal/cotahist -run RealSample -v
```

O repositório não contém dados da B3; testes usam arquivos sintéticos
(`internal/cotahist/cotahisttest`) e, opcionalmente, um arquivo real apontado
por `DIDI_SAMPLE`.
