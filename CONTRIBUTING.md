# Como contribuir com o Didi

**Idioma:** Português · [English](CONTRIBUTING.en.md)

Obrigado pelo interesse. Este documento diz o que cabe no projeto, como
preparar o ambiente e o que um pull request precisa ter para ser aceito.

## Antes de escrever código

O Didi tem três regras de produto que decidem o que entra. Elas estão
registradas como decisões de arquitetura e valem para qualquer contribuição:

1. **Fatos e derivações declaradas, nunca juízo.** O Didi não recomenda
   comprar, vender ou manter, não dá nota e não ranqueia por mérito. Um
   recurso novo precisa ser um fato com proveniência ou uma estatística
   derivada que declara como foi calculada. Leia a
   [ADR-0001](docs/design/adr/0001-recomendacoes.md), incluindo a regra 2-A
   sobre triagem.
2. **Nada é inferido em silêncio.** Ausência não é zero; preço nominal não é
   ajustado; proposto não é confirmado. Se falta um dado, a resposta diz que
   falta e por quê.
3. **O Didi não apura imposto.** A carteira expõe insumos, não o valor
   devido. Leia a [ADR-0002](docs/design/adr/0002-carteira-custo-caixa-imposto.md).

Para mudanças maiores (uma fonte de dados nova, um comando novo, uma mudança
de schema), abra uma issue descrevendo o problema antes do pull request. As
fases já feitas foram precedidas de um documento curto em
[`docs/design/`](docs/design/); o mesmo formato serve para propostas novas.

## Ambiente

Você precisa de Go na versão indicada em [`go.mod`](go.mod). Não há CGO nem
outra dependência de sistema.

```sh
git clone https://github.com/phbpx/didi.git
cd didi
go build -o didi ./cmd/didi
go test ./...
```

O repositório **não contém dados de mercado**, e os testes não precisam
deles: usam arquivos sintéticos gerados por pacotes de apoio
(`internal/cotahist/cotahisttest`, `internal/proventos/proventostest`,
`internal/pdftext/pdftexttest`). Para conferir o leitor contra um arquivo
real seu, sem incluí-lo no repositório:

```sh
DIDI_SAMPLE=~/Downloads/COTAHIST_D02032026.ZIP go test ./internal/cotahist -run RealSample -v
```

Para experimentar sem tocar na sua base, use um diretório de dados à parte:

```sh
./didi --data /tmp/didi-dev status
```

## O que um pull request precisa ter

- **Testes.** Comportamento novo vem com teste; correção de bug vem com o
  teste que falhava antes. Os testes descrevem o comportamento visível, não a
  implementação.
- **Formatação e análise limpas.** `gofmt -l .` não imprime nada e
  `go vet ./...` passa. A integração contínua roda os dois, mais
  `go mod tidy` e `go test -race ./...`.
- **Documentação nas duas línguas.** O que muda para quem usa precisa
  aparecer em [`docs/pt/`](docs/pt/) e em [`docs/en/`](docs/en/). Se você só
  escreve em uma das línguas, diga isso no pull request e alguém completa a
  outra.
- **Nenhum dado.** Nada de arquivos da B3, PDFs da CVM, bancos SQLite ou
  dados de carteira, nem em testes. O `.gitignore` já barra os casos comuns.
- **Mudança de schema** vem com migração a partir da versão anterior
  (`internal/store`) e teste que abre uma base antiga.
- **As quatro portas juntas.** CLI, MCP, HTTP e `pkg/didi` expõem o mesmo
  núcleo com os mesmos contratos. Um recurso de consulta novo deve chegar a
  todas, ou o pull request deve dizer por que não.
- **Nomes de sinais** descrevem a condição, nunca a ação. `signals.CheckName`
  rejeita o vocabulário de conselho e os testes aplicam a regra.

## Estilo

- Go idiomático, sem dependências novas sem necessidade. O projeto se apoia
  na biblioteca padrão.
- Comentários explicam o porquê e a origem de uma regra, com referência ao
  documento de decisão quando existe.
- Mensagens de erro e saídas da ferramenta são em inglês; documentação e
  decisões de projeto, em português e inglês.
- Mensagens de commit: uma linha de resumo no imperativo, e no corpo o que
  mudou e por quê.

## Relatando problemas

Use os modelos de issue. Inclua a saída de `didi version` e os comandos que
reproduzem o problema. **Não cole dados da sua carteira.** Para falhas de
segurança, siga o [SECURITY.md](SECURITY.md) em vez de abrir uma issue
pública.

## Licença

Ao contribuir, você concorda que sua contribuição seja distribuída sob a
[licença MIT](LICENSE) do projeto.
