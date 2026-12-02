package store

import (
	"path/filepath"
	"testing"
)

func TestOpenMigratesOnceAndReopens(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ms, _ := migrations()
	var v int
	db.QueryRow(`PRAGMA user_version`).Scan(&v)
	if v != len(ms) {
		t.Errorf("user_version = %d, want %d", v, len(ms))
	}
	db.Close()
	db, err = Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO stations (name, spec, started_at, ends_at, budget_usd) VALUES ('a', '{}', 1, 2, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO stations (name, spec, started_at, ends_at, budget_usd) VALUES ('b', '{}', 1, 2, 1)`); err == nil {
		t.Error("two active stations must be refused")
	}
}
