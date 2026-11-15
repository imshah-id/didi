# Backup and restore

**Language:** [Português](../pt/backup.md) · English

This page explains how to make a backup of Didi's base (the local database),
what it contains, how to restore it and how to check that the restore worked.
It is for people who maintain a base they do not want to rebuild from scratch,
especially if they recorded manual events or a portfolio, which cannot be
downloaded again from any source.

## What is in the data directory

Everything Didi needs is in a single data directory: by default `~/.didi`, or
whatever is in `$DIDI_HOME`, or whatever you pass in `--data DIR`.

| Path | Contents |
| --- | --- |
| `didi.db` | The SQLite base: observations, instruments, imports, conflicts, events, reference series, portfolio and the revision. |
| `didi.db-wal` | SQLite's WAL journal. It may exist while a process is running and after it. |
| `didi.db-shm` | The WAL's shared memory. |
| `originals/` | A copy of each imported COTAHIST file, with the name prefixed by the first 16 characters of the SHA-256 of its content. |
| `originals/cvm/`, `originals/bcb/`, `originals/manual/`, `originals/portfolio/` | The source files of the other imports: files from the CVM (the Brazilian securities regulator), responses from the Banco Central, CSVs of manual events and imported portfolio files. |
| `incoming/` | The inbox folder of `didi update` and of the downloads. It is not part of the base. |

The data itself (quotes, events, rates, movements) is all in `didi.db`. The
folders under `originals/` keep the files it came from, for traceability.

## Personal data in the backup

The base includes the portfolio: the movements you recorded live in the
`portfolios`, `movements` and `movement_changes` tables of `didi.db`, and the
imported portfolio files live in `originals/portfolio/`. The copy of the
database takes the portfolio with it, by design decision: one base, one
revision, one backup
([ADR-0002](../design/adr/0002-carteira-custo-caixa-imposto.md) (in Portuguese), D4).

Keep the backup as you would keep a brokerage statement.

## Make the backup

```sh
didi backup /path/to/an/empty/directory
```

Illustrative output:

```
backup written to /path/to/an/empty/directory: database 180.5 MB (revision 42), 12 original file(s)
restore: didi --data /path/to/an/empty/directory <command>   (or copy the directory over the data dir)
```

What the command does:

- **It copies the database with `VACUUM INTO`.** The result is a single
  `didi.db`, compact and consistent, even with the WAL in use. There is no
  need to stop any Didi process to make the backup.
- **It copies the files in `originals/`, with the subfolders.** The COTAHIST
  files go, and so do the source files of the other imports (`cvm/`, `bcb/`,
  `manual/`, `portfolio/`). The ones that already exist at the destination are
  skipped. The count reported in the output includes all of them.
- **It refuses a destination that already has a `didi.db`.** A backup never
  overwrites another; the message asks for an empty directory. If the
  directory does not exist, it is created.
- **It reports the base revision at the time of the backup.** Note it down
  together with the backup: it is used to check the restore.

With `--json`, the result carries the fields `dir`, `db_bytes`, `originals`
and `revision`:

```sh
didi --json backup /path/to/an/empty/directory
```

### What `didi backup` does not copy

- **The `incoming/` folder.** Files that are there and have not been imported
  yet are not part of the base.
- **The MCP client configuration** (for example, the entry created with
  `claude mcp add`). It points to the binary, not to the data.
- **The `didi` binary.** Reinstall or rebuild it from the repository.

### Alternative without the binary

With **no** `didi` process running, copy the whole directory: `didi.db`,
`didi.db-wal` and `didi.db-shm` (if they exist) and `originals/` with its
subfolders.

```sh
cp -R ~/.didi /path/to/the/copy
```

Copying only `didi.db` when there is a pending WAL loses the latest
transactions. When in doubt, prefer `didi backup`, which does not have this
risk.

## Restore

A backup **is** a valid data directory. There are two ways to use it.

Directly, pointing Didi at it:

```sh
didi --data /path/to/the/copy coverage
```

Or in place of the default directory, preserving the previous one:

```sh
mv ~/.didi ~/.didi.old
cp -R /path/to/the/copy ~/.didi
didi coverage
```

## Check the restore

1. Compare the revision with the one noted with the backup. `didi status`
   shows the `revision` line, and `didi imports` ends with `base revision N`.
2. Run a query with a known result, for example `didi coverage` or
   `didi query` for a ticker and a range that you know how to check.
3. If the base has a portfolio, check `didi portfolio list`.

## Verified guarantees

The behavior is covered by the automated test `TestBackupAndRestore`
(`internal/ingest/backup_test.go`): queries run on the backup return the same
items and the same revision as the original base, and a new import run on the
backup works and preserves the source file in `originals/`.

## See also

- [Getting started](getting-started.md)
- [Troubleshooting and frequent questions](troubleshooting.md)
- [Architecture](architecture.md)
- [Portfolio](portfolio.md)
