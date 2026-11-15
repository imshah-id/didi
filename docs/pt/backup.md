# Cópia e restauração

**Idioma:** Português · [English](../en/backup.md)

Esta página explica como fazer uma cópia de segurança da base do Didi, o que
ela contém, como restaurá-la e como conferir que a restauração deu certo. É
para quem mantém uma base que não quer reconstruir do zero, em especial se
registrou eventos manuais ou uma carteira, que não podem ser baixados de novo
de nenhuma fonte.

## O que há no diretório de dados

Tudo o que o Didi precisa está em um único diretório de dados: por padrão
`~/.didi`, ou o que estiver em `$DIDI_HOME`, ou o que você passar em
`--data DIR`.

| Caminho | Conteúdo |
| --- | --- |
| `didi.db` | A base SQLite: observações, instrumentos, cargas, conflitos, eventos, séries de referência, carteira e a revisão. |
| `didi.db-wal` | O journal WAL do SQLite. Pode existir enquanto um processo roda e depois dele. |
| `didi.db-shm` | A memória compartilhada do WAL. |
| `originals/` | Cópia de cada arquivo COTAHIST importado, com o nome prefixado pelos 16 primeiros caracteres do SHA-256 do conteúdo. |
| `originals/cvm/`, `originals/bcb/`, `originals/manual/`, `originals/portfolio/` | Os arquivos de origem das outras cargas: arquivos da CVM, respostas do Banco Central, CSVs de eventos manuais e arquivos de carteira importados. |
| `incoming/` | A pasta de entrada de `didi update` e dos downloads. Não é parte da base. |

Os dados em si (cotações, eventos, taxas, movimentações) estão todos no
`didi.db`. As pastas de `originals/` guardam os arquivos de onde eles vieram,
para rastreabilidade.

## Dado pessoal na cópia

A base inclui a carteira: as movimentações que você registrou ficam nas
tabelas `portfolios`, `movements` e `movement_changes` do `didi.db`, e os
arquivos de carteira importados ficam em `originals/portfolio/`. A cópia do
banco leva a carteira junto, por decisão de projeto: uma base, uma revisão, um
backup ([ADR-0002](../design/adr/0002-carteira-custo-caixa-imposto.md), D4).

Guarde a cópia como guardaria um extrato.

## Fazer a cópia

```sh
didi backup /caminho/para/um/diretorio/vazio
```

Saída ilustrativa:

```
backup written to /caminho/para/um/diretorio/vazio: database 180.5 MB (revision 42), 12 original file(s)
restore: didi --data /caminho/para/um/diretorio/vazio <command>   (or copy the directory over the data dir)
```

O que o comando faz:

- **Copia o banco com `VACUUM INTO`.** O resultado é um `didi.db` único,
  compacto e consistente, mesmo com o WAL em uso. Não é preciso parar nenhum
  processo do Didi para fazer a cópia.
- **Copia os arquivos de `originals/`, com as subpastas.** Vão os COTAHIST e
  também os arquivos de origem das outras cargas (`cvm/`, `bcb/`, `manual/`,
  `portfolio/`). Os que já existem no destino são pulados. A contagem
  informada na saída inclui todos.
- **Recusa um destino que já tenha `didi.db`.** Uma cópia nunca sobrescreve
  outra; a mensagem pede um diretório vazio. Se o diretório não existir, ele é
  criado.
- **Informa a revisão da base no momento da cópia.** Anote-a junto com a
  cópia: ela serve para conferir a restauração.

Com `--json`, o resultado traz os campos `dir`, `db_bytes`, `originals` e
`revision`:

```sh
didi --json backup /caminho/para/um/diretorio/vazio
```

### O que `didi backup` não copia

- **A pasta `incoming/`.** Arquivos que estão ali e ainda não foram importados
  não fazem parte da base.
- **A configuração do cliente MCP** (por exemplo, a entrada criada com
  `claude mcp add`). Ela aponta para o binário, não para os dados.
- **O binário `didi`.** Reinstale ou recompile a partir do repositório.

### Alternativa sem o binário

Com **nenhum** processo `didi` em execução, copie o diretório inteiro:
`didi.db`, `didi.db-wal` e `didi.db-shm` (se existirem) e `originals/` com as
suas subpastas.

```sh
cp -R ~/.didi /caminho/da/copia
```

Copiar só o `didi.db` quando há um WAL pendente perde as últimas transações.
Na dúvida, prefira `didi backup`, que não tem esse risco.

## Restaurar

Uma cópia **é** um diretório de dados válido. Há duas formas de usá-la.

Diretamente, apontando o Didi para ela:

```sh
didi --data /caminho/da/copia coverage
```

Ou no lugar do diretório padrão, preservando o anterior:

```sh
mv ~/.didi ~/.didi.old
cp -R /caminho/da/copia ~/.didi
didi coverage
```

## Conferir a restauração

1. Compare a revisão com a anotada na cópia. `didi status` mostra a linha
   `revision`, e `didi imports` termina com `base revision N`.
2. Faça uma consulta de resultado conhecido, por exemplo `didi coverage` ou
   `didi query` de um ticker e um intervalo que você saiba conferir.
3. Se a base tem carteira, confira `didi portfolio list`.

## Garantias verificadas

O comportamento é coberto pelo teste automatizado `TestBackupAndRestore`
(`internal/ingest/backup_test.go`): consultas feitas na cópia devolvem os
mesmos itens e a mesma revisão da base original, e uma nova carga feita na
cópia funciona e preserva o arquivo de origem em `originals/`.

## Veja também

- [Primeiros passos](getting-started.md)
- [Solução de problemas e perguntas frequentes](troubleshooting.md)
- [Arquitetura](architecture.md)
- [Carteira](portfolio.md)
