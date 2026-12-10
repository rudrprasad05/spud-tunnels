// Package store is the per-device SQLite database: WAL mode, pure-Go driver,
// migrations embedded in the binary.
package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// SchemaVersion is the number of the newest embedded migration.
func SchemaVersion() int {
	entries, _ := fs.ReadDir(migrationFS, "migrations")
	return len(entries)
}

type DB struct {
	*sql.DB
	Path string
}

// Open opens (creating if needed) dir/agent.db and applies migrations.
func Open(dir string) (*DB, error) {
	return OpenFile(filepath.Join(dir, "agent.db"))
}

// OpenFile opens a database at an explicit path.
func OpenFile(path string) (*DB, error) {
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	sdb, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	sdb.SetMaxOpenConns(4)
	db := &DB{DB: sdb, Path: path}
	if err := db.migrate(); err != nil {
		sdb.Close()
		return nil, err
	}
	return db, nil
}

func (d *DB) migrate() error {
	if _, err := d.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		return err
	}
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		v, err := strconv.Atoi(strings.SplitN(name, "_", 2)[0])
		if err != nil {
			return fmt.Errorf("bad migration name %q", name)
		}
		var have int
		if err := d.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version=?`, v).Scan(&have); err != nil {
			return err
		}
		if have > 0 {
			continue
		}
		body, _ := fs.ReadFile(migrationFS, "migrations/"+name)
		tx, err := d.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", name, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES (?,?)`, v, time.Now().Unix()); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Version returns the highest applied migration.
func (d *DB) Version() int {
	var v sql.NullInt64
	_ = d.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&v)
	return int(v.Int64)
}

// SizeBytes returns the database size in bytes (pages in use).
func (d *DB) SizeBytes() int64 {
	var pages, size, free int64
	_ = d.QueryRow(`PRAGMA page_count`).Scan(&pages)
	_ = d.QueryRow(`PRAGMA page_size`).Scan(&size)
	_ = d.QueryRow(`PRAGMA freelist_count`).Scan(&free)
	return (pages - free) * size
}

func (d *DB) KVGet(ctx context.Context, key string) (string, bool) {
	var v string
	if err := d.QueryRowContext(ctx, `SELECT value FROM kv WHERE key=?`, key).Scan(&v); err != nil {
		return "", false
	}
	return v, true
}

func (d *DB) KVSet(ctx context.Context, key, value string) error {
	_, err := d.ExecContext(ctx, `INSERT INTO kv(key,value,updated_at) VALUES(?,?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`, key, value, time.Now().Unix())
	return err
}

func (d *DB) KVDelete(ctx context.Context, key string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM kv WHERE key=?`, key)
	return err
}
