# Arquitetura

**Idioma:** Português · [English](../en/architecture.md)

Esta página descreve como o Didi é construído: os princípios de desenho, os pacotes do módulo Go, o diretório de dados, o banco SQLite e o caminho que um dado percorre do arquivo até uma resposta. É para quem quer contribuir com o código e para quem quer entender por que o Didi se comporta como se comporta.

## Princípios de desenho

O Didi separa três coisas e nunca as mistura.

| Camada | O que é | Onde vive | Exemplos |
| --- | --- | --- | --- |
| **Fatos com proveniência** | O que uma fonte publicou ou o que você registrou, com a origem guardada | Gravados no banco | Uma cotação (aponta para a carga e a linha do arquivo), um evento da CVM (aponta para o documento), uma movimentação da carteira |
| **Derivações declaradas** | Tudo o que é calculado a partir dos fatos | Calculado a cada consulta, nunca gravado | Série ajustada, indicadores, sinais, triagem, posição, preço médio, rentabilidade |
| **Juízo** | Se algo é bom, caro, barato, se é hora de comprar | **Fora do Didi** | Fica com a pessoa ou com o sistema que consome os dados |

Disso saem as regras que você encontra em todo o código:

- **Nada é inferido em silêncio.** Quando o Didi supõe algo (um aporte implícito, um provento estimado, uma data ex derivada do calendário), a resposta diz. Quando não consegue calcular, diz o motivo em vez de preencher. As ressalvas viajam com os resultados: vários pacotes exportam uma variável `Notes` que acompanha cada resposta.
- **A série bruta nunca muda.** Preços ajustados não são gravados. Uma cotação só é substituída por decisão explícita sua sobre um conflito.
- **Fatos de fonte não são editados.** Uma correção cria um registro novo e cancela o anterior, com ponteiro entre os dois, motivo e trilha de auditoria. Vale para eventos e para movimentações.
- **Só o que está confirmado entra nos cálculos.** Uma proposta do detector não altera nenhuma série até uma pessoa confirmá-la.
- **Contador de revisão.** Um número inteiro, incrementado em cada transação que altera dados. Toda resposta informa a revisão em que foi calculada, e os cursores de paginação são presos a ela: se a base mudar entre duas páginas, o cursor é recusado em vez de costurar estados diferentes.
- **Sem recomendação e sem imposto.** O Didi expõe fatos e estatísticas; não recomenda operações ([ADR-0001](../design/adr/0001-recomendacoes.md)) e não apura imposto ([ADR-0002](../design/adr/0002-carteira-custo-caixa-imposto.md)).
- **Valores exatos.** Dinheiro é inteiro em centavos, valores de proventos e taxas são inteiros em escala fixa, datas são texto ISO. Ponto flutuante só aparece nas estatísticas derivadas, que não são gravadas.

## Visão geral

```text
   arquivos e fontes                  núcleo                          portas
 ┌────────────────────┐
 │ COTAHIST (B3)      │──┐
 │ índice IPE e PDFs  │  │   ┌──────────────────────────┐
 │   (CVM)            │──┼──▶│ ingestão                 │
 │ séries SGS (BCB)   │  │   │ ingest · events ·        │
 │ CSV e extratos     │──┘   │ benchmarks · portfolio   │
 │   (você)           │      └────────────┬─────────────┘
 └────────────────────┘                   │ transação atômica,
                                          │ SHA-256, revisão
                                          ▼
                             ┌──────────────────────────┐
                             │ store: SQLite (didi.db)  │
                             │ fatos + proveniência     │
                             │ + originals/             │
                             └────────────┬─────────────┘
                                          │ leitura
                                          ▼
                             ┌──────────────────────────┐      ┌─ CLI   (didi ...)
                             │ consultas e derivações   │      ├─ MCP   (didi mcp)
                             │ query · events (ajuste) ·│─────▶├─ HTTP  (didi serve)
                             │ analytics · signals ·    │      └─ Go    (pkg/didi)
                             │ screen · benchmarks ·    │
                             │ portfolio                │   mesmos tipos, mesmos
                             └──────────────────────────┘   contratos, mesmas notas
```

## Organização do módulo

O módulo é `github.com/phbpx/didi`, em Go, sem CGO (o driver SQLite é `modernc.org/sqlite`, em Go puro).

| Pacote | Papel |
| --- | --- |
| `cmd/didi` | O executável; só chama `internal/cli` |
| `pkg/didi` | Fachada importável: um cliente sobre um diretório de dados local, com as mesmas operações e tipos das outras portas. A base de mercado é só leitura; a carteira é leitura e escrita |
| `internal/store` | Dono do banco SQLite: abertura, migração de schema, revisão, backup |
| `internal/types/civil` | Data de calendário sem hora nem fuso (a data de um pregão) |
| `internal/types/dec` | Decimais exatos: dinheiro como centavos inteiros |
| `internal/cotahist` | Leitor dos arquivos COTAHIST de largura fixa (TXT ou ZIP) |
| `internal/ingest` | Carga dos COTAHIST no banco: atômica, idempotente, com conflitos explícitos e proveniência |
| `internal/updater` | Atualização: importa o que há de novo em `incoming` e, se pedido, baixa os diários que faltam |
| `internal/b3source` | Download dos COTAHIST da B3 (opcional, sequencial, com pausa) |
| `internal/cvmsource` | Download do índice IPE e dos documentos da CVM |
| `internal/bcbsource` | Download das séries do SGS do Banco Central |
| `internal/cvmindex` | Leitor do índice IPE (sem rede) |
| `internal/pdftext` | Extração de palavras posicionadas de PDFs gerados por sistema |
| `internal/proventos` | Leitor do "Relatório de Proventos" da CVM sobre as palavras posicionadas; falhas viram problemas declarados, não palpites |
| `internal/events` | Núcleo de eventos: documentos, eventos, detector de saltos, confirmação manual, regra de reapresentação e cálculo da série ajustada |
| `internal/query` | Lado de leitura: a interpretação única dos dados que toda porta usa (instrumentos, histórico, última cotação, cobertura, cargas) |
| `internal/indicators` | Estatísticas puras sobre uma série diária (retorno, CAGR, volatilidade, drawdown, médias); sem banco e sem rede |
| `internal/analytics` | Junta a série (bruta ou ajustada) com `indicators`: uma só resposta para "quanto rendeu" em todas as portas |
| `internal/benchmarks` | Séries de referência (CDI, SELIC, IPCA), comparação com benchmark e retorno real |
| `internal/signals` | Condições factuais e datadas de um papel; sem juízo e sem agregação |
| `internal/screen` | Triagem: quais papéis satisfazem os critérios dados por quem pergunta; sem critérios embutidos |
| `internal/portfolio` | Núcleo da carteira: livro de movimentações e tudo o que se deriva dele |
| `internal/xlsx` | Leitor mínimo de planilhas `.xlsx`, só com a biblioteca padrão |
| `internal/csvout` | Saída CSV, igual para a CLI e para a API HTTP, nos dialetos `en` e `br` |
| `internal/cli` | A linha de comando: administração e consultas |
| `internal/mcpserver` | Servidor MCP: adaptador fino sobre os núcleos, com as ressalvas repetidas na descrição de cada ferramenta |
| `internal/httpapi` | API JSON local, somente leitura |

Pacotes de apoio a testes: `internal/cotahist/cotahisttest`, `internal/pdftext/pdftexttest` e `internal/proventos/proventostest`.

Só três pacotes acessam a rede (`b3source`, `cvmsource`, `bcbsource`), e apenas quando um comando de atualização os chama.

## Diretório de dados

Tudo fica em um diretório: `~/.didi` por padrão, ou o valor de `$DIDI_HOME`, ou o de `--data DIR`.

```text
~/.didi/
├── didi.db              banco SQLite (em modo WAL há também didi.db-wal e didi.db-shm)
├── originals/           cópia de cada arquivo importado (os COTAHIST ficam aqui)
│   ├── cvm/             índices IPE e PDFs do Relatório de Proventos
│   ├── bcb/             respostas do SGS do Banco Central
│   ├── manual/          CSVs de eventos importados
│   └── portfolio/       CSVs e extratos da carteira
└── incoming/            onde você deixa os COTAHIST para `didi update`
    └── cvm/             índices IPE baixados
```

O diretório é autocontido: copiar a pasta é copiar a base. Para uma cópia consistente com o Didi em uso, veja [Backup](backup.md).

## Banco de dados

Um único arquivo SQLite, aberto com `journal_mode = WAL`, `synchronous = NORMAL`, chaves estrangeiras ligadas e `busy_timeout` de 5 segundos. O schema está na **versão 5**; a migração é automática ao abrir, um passo por versão, cada um em sua transação. Um banco de versão mais nova que o binário é recusado.

O schema é o contrato: os pacotes escrevem o próprio SQL contra ele, sem camada de repositório.

| Tabela | Desde | O que guarda |
| --- | --- | --- |
| `meta` | v1 | Pares chave e valor: `schema_version` e `revision` |
| `imports` | v1 | Uma linha por tentativa de carga, bem-sucedida ou não: tipo (`kind`), nome, SHA-256, tamanho, horários, status, contagens, revisão. Cobre COTAHIST, índices da CVM, séries do Banco Central, CSVs de eventos e arquivos da carteira |
| `instruments` | v1 | A identidade a que uma observação pertence: ticker, tipo de mercado, prazo e código BDI, com os campos descritivos mais recentes |
| `observations` | v1 | Uma linha por instrumento e pregão: preços, quantidade, volume, ISIN, moeda, fator de cotação, e a carga e a linha de origem |
| `conflicts` | v1 | Mesma observação com valores diferentes em cargas distintas; o dado existente fica até a resolução |
| `event_documents` | v2 | Um documento de origem por (fonte, protocolo, versão): metadados do índice, link, SHA-256, caminho do arquivo, status e nota |
| `events` | v2 | Eventos corporativos por ISIN: tipo, datas, valor ou fator, status, origem, documento e linha, ponteiros `supersedes_id` e `superseded_by`, motivo, revisão |
| `event_changes` | v2 | Trilha de auditoria dos eventos: ação, antes, depois, motivo, revisão |
| `reference_series` | v3 | Pontos das séries de referência (CDI, SELIC, IPCA), em escala fixa; nunca sobrescritos |
| `portfolios` | v4 | Carteiras nomeadas |
| `movements` | v4 | Movimentações registradas: tipo, data, ISIN e ticker, quantidade, preço, custos, valor, evento, conta, nota, origem, carga e linha, status, motivo, revisão |
| `movement_changes` | v4 | Trilha de auditoria das movimentações |
| `asset_classes` | v5 | Classes de ativo fixadas por você para um ISIN |

Repare no que **não** tem tabela: preços ajustados, indicadores, sinais, posições, caixa, rentabilidade. A única informação "interpretada" que é gravada é a classe de ativo fixada à mão, porque é um fato que você declarou, não um valor calculado.

## Quatro portas sobre um núcleo

| Porta | Pacote | Para quem | Escrita? |
| --- | --- | --- | --- |
| CLI (`didi ...`) | `internal/cli` | Você, no terminal; scripts | Sim: é a porta de administração (cargas, eventos, carteira) |
| MCP (`didi mcp`) | `internal/mcpserver` | Assistentes, por stdio | Não |
| HTTP (`didi serve`) | `internal/httpapi` | Outro processo ou linguagem, em `127.0.0.1` | Não |
| Go (`pkg/didi`) | `pkg/didi` | Um programa Go no mesmo processo | Só na carteira |

As portas são adaptadores finos. Nenhuma tem regra de negócio própria: todas chamam os mesmos serviços (`query`, `events`, `analytics`, `signals`, `screen`, `benchmarks`, `portfolio`) e devolvem as mesmas estruturas, serializadas em JSON com os mesmos nomes de campo. Por isso:

- `didi --json indicators PETR4`, a ferramenta MCP `get_indicators`, `GET /v1/indicators` e `Client.Indicators` devolvem o mesmo objeto;
- as notas (`notes`), os avisos (`warnings`) e a revisão (`revision`) acompanham a resposta em qualquer porta; a API HTTP repete a revisão no cabeçalho `X-Didi-Revision`;
- o CSV da CLI e o da API HTTP saem do mesmo pacote (`internal/csvout`);
- a carteira pode ser escondida do MCP e do HTTP com `--no-portfolio`.

Referências: [CLI](cli.md), [MCP](mcp.md), [API HTTP](http-api.md), [Pacote Go](go-package.md).

## Como uma carga flui

```text
arquivo COTAHIST ─▶ cotahist (leitor) ─▶ ingest (classifica) ─▶ store (uma transação)
```

1. **Identificação.** O arquivo é lido e seu SHA-256 é calculado. Se o mesmo conteúdo já foi carregado com sucesso, a tentativa é registrada como `noop` e nada mais acontece.
2. **Leitura.** `internal/cotahist` abre o TXT ou o ZIP, valida cabeçalho e rodapé e entrega os registros de cotação um a um.
3. **Escopo.** Só o mercado à vista é guardado; o resto é contado como fora do escopo.
4. **Classificação.** Cada registro é comparado com o que a base já tem: igual é **duplicata** (contada), diferente é **conflito** (registrado, o existente fica), novo é **aceito** com ponteiro para a carga e a linha.
5. **Conferência.** A soma de aceitos, duplicados, conflitos e fora do escopo precisa bater com o total de registros do arquivo. Um arquivo cujos próprios registros colidem é recusado inteiro.
6. **Gravação.** Tudo acontece em **uma transação**: se algo falhar, nada fica visível. Se algum dado mudou, a revisão é incrementada na mesma transação.
7. **Preservação.** O arquivo original é copiado para `originals/`.

As outras cargas (índice da CVM, CSV de eventos, séries do Banco Central, arquivos da carteira) seguem o mesmo molde: SHA-256 para idempotência, uma linha em `imports`, uma transação, cópia do original.

## Como os eventos fluem

```text
índice IPE ─▶ documentos listados ─▶ PDF ─▶ pdftext ─▶ proventos ─▶ eventos ─▶ regra de
 (cvmindex)    (event_documents)                (palavras)  (linhas)  (confirmado) reapresentação
```

1. **Índice.** `cvmindex` lê o índice IPE; as linhas da categoria "Relatório Proventos" viram documentos com status `listed`.
2. **Documento.** Cada documento listado é baixado (ou lido do disco) e guardado em `originals/cvm`.
3. **Leitor.** `pdftext` extrai as palavras com suas coordenadas; `proventos` se ancora nos rótulos do formulário e lê as células por coluna. Se algo não fecha, o documento fica `pending` com os problemas listados. Não há leitura "aproximada".
4. **Eventos.** Cada linha do formulário vira um evento `confirmado`, de origem `cvm_ipe`, ligado ao documento e à linha.
5. **Reapresentação.** Na mesma transação: uma linha idêntica à de outro documento não cria evento; uma versão mais nova do mesmo protocolo cancela os eventos da anterior; e a regra de reapresentação entre protocolos substitui, linha a linha, a versão menor pela maior. O que a regra não decide fica para uma pessoa. Detalhes em [Eventos corporativos](events.md#reapresentações-e-duplicatas).

Em paralelo, o detector de saltos de preço cria eventos `proposto`, e os comandos manuais criam, confirmam, substituem ou cancelam eventos. Toda mudança de estado vai para `event_changes`.

## Como as visões derivadas são calculadas

Nenhuma delas é gravada. Cada consulta recalcula a partir dos fatos:

| Visão | Como é calculada |
| --- | --- |
| Série ajustada | `events` lê a série bruta inteira do papel e os eventos `confirmado` dos seus ISINs e aplica fatores multiplicativos de trás para a frente; só depois recorta a janela pedida. Trechos que não podem ser ajustados saem marcados |
| Indicadores | `analytics` escolhe a série (ajustada ou bruta) e entrega os fechamentos a `indicators`, que é puro |
| Sinais | `signals` combina a série bruta, a ajustada e os eventos em condições nomeadas e datadas, cada uma com a fonte e a janela usadas |
| Triagem | `screen` calcula os sinais do universo declarado e filtra pelos critérios de quem perguntou, contando o que não pôde ser avaliado |
| Comparações e retorno real | `benchmarks` alinha a série do papel com uma série de referência ou com um ETF da base nas datas comuns |
| Carteira | `portfolio` reprocessa o livro inteiro de movimentações, aplicando os eventos confirmados nas datas certas, e daí tira posição, caixa, proventos e rentabilidade |

**Por que nada derivado é gravado:**

- **Uma só fonte de verdade.** Se o preço ajustado fosse gravado, haveria dois números para o mesmo dia e a dúvida sobre qual está em dia.
- **Os fatos mudam.** Um evento confirmado, corrigido ou cancelado hoje altera a série ajustada de todo o passado. Recalcular é sempre certo; invalidar cache é onde os erros moram.
- **Auditoria.** Uma resposta declara a revisão e os eventos usados. Com a mesma revisão, a mesma pergunta dá a mesma resposta.
- **O custo compensa.** A base é local; recalcular custa pouco perto do risco de servir um número desatualizado.

## Testes

```sh
go test ./...
```

- **Não há dados reais no repositório.** Os testes constroem os próprios arquivos:
  - `internal/cotahist/cotahisttest` gera arquivos COTAHIST sintéticos;
  - `internal/pdftext/pdftexttest` gera PDFs pequenos e reais a partir de palavras posicionadas, com a mesma estrutura dos formulários da CVM;
  - `internal/proventos/proventostest` monta o leiaute do Formulário de Proventos, de modo que o leitor é testado de ponta a ponta (bytes, palavras, registros) sem nenhum documento da CVM.
- Os testes de banco usam um SQLite em memória (`store.Open(":memory:")`).
- Um teste opcional do leitor de COTAHIST roda contra um arquivo real que você mesmo fornece, apontado pela variável `DIDI_SAMPLE`; sem ela, é pulado:

```sh
DIDI_SAMPLE=~/Downloads/COTAHIST_D02032026.ZIP go test ./internal/cotahist -run RealSample -v
```

## Para ir mais fundo

O histórico de desenho fica em `docs/design/` (em português):

| Documento | Assunto |
| --- | --- |
| [PRD](../design/PRD.md) | A base de cotações, as garantias de carga, o MCP |
| [PRD-F6](../design/PRD-F6-EVENTOS.md) | Eventos corporativos e série ajustada; §6 e §14 trazem as regras de reapresentação |
| [PRD-F7](../design/PRD-F7-INTEGRACAO.md) | Indicadores, API HTTP e pacote Go |
| [PRD-F8](../design/PRD-F8-SINAIS.md) | Sinais |
| [PRD-F9](../design/PRD-F9-BENCHMARK.md) | Benchmarks e retorno real |
| [PRD-F11](../design/PRD-F11-CARTEIRA.md) | Carteira |
| [PRD-F12](../design/PRD-F12-TRIAGEM.md) | Triagem por sinais |
| [ADR-0001](../design/adr/0001-recomendacoes.md) | Por que o Didi não recomenda |
| [ADR-0002](../design/adr/0002-carteira-custo-caixa-imposto.md) | Carteira: custo médio, caixa implícito, imposto fora |
| [Roadmap](../design/ROADMAP.md) | Fases entregues e próximas |

Esses documentos registram as decisões na época em que foram tomadas. Quando divergirem do código, vale o código.

## Veja também

- [Conceitos](concepts.md)
- [Fontes de dados, limites e aviso legal](data-sources.md)
- [Eventos corporativos e série ajustada](events.md)
- [Carteira](portfolio.md)
- [Pacote Go](go-package.md)
