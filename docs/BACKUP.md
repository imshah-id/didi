# Cópia e restauração (PRD RF-09)

Tudo que o Didi precisa está em um único diretório de dados — por padrão
`~/.didi` (ou `$DIDI_HOME`, ou `--data DIR`):

```
~/.didi/
  didi.db          base SQLite (observações, instrumentos, cargas, conflitos, revisão)
  didi.db-wal      journal WAL (pode existir enquanto/depois de um processo rodar)
  didi.db-shm      memória compartilhada do WAL
  originals/       cópia de cada arquivo COTAHIST importado, prefixada pelo SHA-256
```

## Fazer a cópia

```sh
didi backup /caminho/para/um/diretorio/vazio
```

- Usa `VACUUM INTO`: gera um `didi.db` **consistente e compacto** mesmo com
  o WAL em uso, então não é preciso parar nada.
- Copia `originals/` (os arquivos são endereçados por conteúdo; os que já
  existem no destino são pulados).
- Recusa um diretório que já contenha `didi.db` — uma cópia nunca sobrescreve
  outra.
- Informa a revisão da base no momento da cópia; guarde-a com a cópia.

Alternativa sem o binário: com **nenhum** `didi` em execução, copie o
diretório inteiro (`didi.db`, `didi.db-wal` e `didi.db-shm` se existirem, e
`originals/`). Copiar só o `didi.db` com um WAL pendente perde as últimas
transações.

## Restaurar

Uma cópia **é** um diretório de dados válido. Duas opções:

```sh
# a) usar a cópia diretamente
didi --data /caminho/da/copia coverage

# b) colocá-la no lugar do diretório padrão
mv ~/.didi ~/.didi.old
cp -R /caminho/da/copia ~/.didi
didi coverage
```

Depois de restaurar, confira a revisão (`didi imports` mostra `base revision`)
contra a anotada na cópia, e faça uma consulta conhecida.

## Garantias verificadas

Teste automatizado `TestBackupAndRestore` (`internal/ingest/backup_test.go`):
consultas na cópia devolvem os mesmos itens e a mesma revisão; uma nova carga
na cópia funciona e preserva o original em `originals/`.

Exercício real registrado no [ROADMAP](ROADMAP.md), F4.

## O que a cópia não cobre

- A configuração do cliente MCP (ex.: entrada em `claude mcp`), que aponta
  para o binário, não para os dados.
- O próprio binário `didi`; recompile a partir do repositório.
