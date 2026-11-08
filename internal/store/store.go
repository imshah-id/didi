// Package store owns the SQLite database: opening, schema migration and the
// few primitives shared by ingestion and queries (revision, timestamps).
//
// It deliberately exposes *sql.DB rather than a repository abstraction; the
// ingest and query packages write their own SQL against the schema in
// schema.sql, which is the contract.
package store

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaSQL string

// SchemaVersion is the version schema.sql produces.
const SchemaVersion = 1

// DB wraps the SQLite connection with Didi's data directory layout.
type DB struct {
	*sql.DB
	// Dir is the data directory; the database file and originals live in it.
	Dir string
}

// Layout inside Dir.
const (
	DBFileName   = "didi.db"
	OriginalsDir = "originals"
)

// Open opens (creating if needed) the database under dir. Pass ":memory:" as
// dir for an ephemeral in-process database (tests).
func Open(dir string) (*DB, error) {
	var dsn string
	if dir == ":memory:" {
		// A shared cache keeps the in-memory DB alive across pool connections.
		dsn = "file::memory:?cache=shared"
	} else {
		if err := os.MkdirAll(filepath.Join(dir, OriginalsDir), 0o755); err != nil {
			return nil, err
		}
		dsn = "file:" + filepath.Join(dir, DBFileName)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if dir == ":memory:" {
		db.SetMaxOpenConns(1)
	}
	for _, p := range []string{
		"PRAGMA journal_mode = WAL",
		"PRAGMA synchronous = NORMAL",
		"PRAGMA foreign_keys = ON",
		"PRAGMA temp_store = FILE",
		"PRAGMA busy_timeout = 5000",
	} {
		if _, err := db.Exec(p); err != nil {
			db.Close()
			return nil, fmt.Errorf("store: %s: %w", p, err)
		}
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return &DB{DB: db, Dir: dir}, nil
}

func migrate(db *sql.DB) error {
	if _, err := db.Exec(schemaSQL); err != nil {
		return fmt.Errorf("store: apply schema: %w", err)
	}
	var v string
	if err := db.QueryRow(`SELECT value FROM meta WHERE key = 'schema_version'`).Scan(&v); err != nil {
		return fmt.Errorf("store: read schema_version: %w", err)
	}
	if n, _ := strconv.Atoi(v); n != SchemaVersion {
		return fmt.Errorf("store: database schema is v%s, this build needs v%d", v, SchemaVersion)
	}
	return nil
}

// OriginalsPath returns where a preserved source file lives.
func (d *DB) OriginalsPath(name string) string {
	return filepath.Join(d.Dir, OriginalsDir, name)
}

// Querier is satisfied by *sql.DB and *sql.Tx.
type Querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Revision returns the current base revision.
func Revision(ctx context.Context, q Querier) (int64, error) {
	var v string
	if err := q.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'revision'`).Scan(&v); err != nil {
		return 0, fmt.Errorf("store: read revision: %w", err)
	}
	return strconv.ParseInt(v, 10, 64)
}

// BumpRevision increments and returns the base revision. Call it inside the
// transaction that changes data, and only when data actually changed.
func BumpRevision(ctx context.Context, q Querier) (int64, error) {
	cur, err := Revision(ctx, q)
	if err != nil {
		return 0, err
	}
	next := cur + 1
	if _, err := q.ExecContext(ctx, `UPDATE meta SET value = ? WHERE key = 'revision'`, strconv.FormatInt(next, 10)); err != nil {
		return 0, fmt.Errorf("store: bump revision: %w", err)
	}
	return next, nil
}

// Now returns the canonical timestamp format stored in the database.
func Now() string { return time.Now().UTC().Format(time.RFC3339) }
