package soloist

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseVersion(t *testing.T) {
	b, err := ParseVersion("soloist 1.4.0.33 build 1796213020 (20261202) (gcedbef4d51) (linux/x86_64)\n")
	if err != nil {
		t.Fatal(err)
	}
	if b.Version != "1.4.0.33" || !b.Built.Equal(time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("got %+v", b)
	}
	if want := time.Date(2027, 3, 2, 0, 0, 0, 0, time.UTC); !b.Expires.Equal(want) {
		t.Errorf("expires %v, want %v", b.Expires, want)
	}
	if _, err := ParseVersion("something else"); err == nil {
		t.Error("want an error for unknown output")
	}
}

func TestEndpoint(t *testing.T) {
	dir := t.TempDir()
	if _, err := Endpoint(dir); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("empty dir: %v", err)
	}
	os.WriteFile(filepath.Join(dir, "ws.addr"), []byte("0.0.0.0\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "ws.port"), []byte("5555\n"), 0o600)
	if ep, err := Endpoint(dir); err != nil || ep != "127.0.0.1:5555" {
		t.Errorf("got %q, %v", ep, err)
	}
	os.WriteFile(filepath.Join(dir, "ws.port"), []byte("nope"), 0o600)
	if _, err := Endpoint(dir); err == nil {
		t.Error("want an error for a bad port")
	}
}

func TestLocate(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	fallback := filepath.Join(dir, "fallback", "soloist")
	if _, err := Locate("", fallback); !errors.Is(err, ErrNotFound) {
		t.Fatalf("nothing installed: %v", err)
	}
	os.MkdirAll(filepath.Dir(fallback), 0o755)
	os.WriteFile(fallback, []byte("#!/bin/sh\n"), 0o755)
	if p, err := Locate("", fallback); err != nil || p != fallback {
		t.Errorf("fallback: %q %v", p, err)
	}
	if _, err := Locate(filepath.Join(dir, "missing"), fallback); err == nil {
		t.Error("a configured path that does not exist must fail, not fall back")
	}
}
