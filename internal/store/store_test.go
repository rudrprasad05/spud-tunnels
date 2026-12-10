package store

import (
	"context"
	"testing"
)

func TestOpenMigratesAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if db.Version() != SchemaVersion() || SchemaVersion() < 1 {
		t.Fatalf("version %d / %d", db.Version(), SchemaVersion())
	}
	var mode string
	db.QueryRow(`PRAGMA journal_mode`).Scan(&mode)
	if mode != "wal" {
		t.Fatalf("journal mode %q", mode)
	}
	db.Close()
	db2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	ctx := context.Background()
	if err := db2.KVSet(ctx, "a", "b"); err != nil {
		t.Fatal(err)
	}
	if v, ok := db2.KVGet(ctx, "a"); !ok || v != "b" {
		t.Fatal(v, ok)
	}
}
