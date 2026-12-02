package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServiceInstallWritesUnitAndEnables(t *testing.T) {
	e := newCLI(t)
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	calls := filepath.Join(t.TempDir(), "calls")
	e.script("systemctl", `echo "$@" >> `+calls+`; [ "$2" = is-active ] && echo inactive; exit 0`)
	e.ok("service", "install")
	unit, err := os.ReadFile(filepath.Join(cfg, "systemd", "user", "tonearm.service"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{" daemon\n", "Restart=on-failure", "RestartPreventExitStatus=4 75", "WantedBy=default.target"} {
		if !strings.Contains(string(unit), want) {
			t.Errorf("unit lacks %q:\n%s", want, unit)
		}
	}
	got, _ := os.ReadFile(calls)
	for _, want := range []string{"--user daemon-reload", "--user enable --now tonearm.service"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("systemctl calls lack %q:\n%s", want, got)
		}
	}
	e.ok("service", "uninstall")
	if _, err := os.Stat(filepath.Join(cfg, "systemd", "user", "tonearm.service")); !os.IsNotExist(err) {
		t.Errorf("unit still there after uninstall: %v", err)
	}
}

func TestServiceInstallRefusesWhileForegroundDaemonRuns(t *testing.T) {
	e := newCLI(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	e.script("systemctl", `[ "$2" = is-active ] && echo inactive; exit 0`)
	dir := e.paths.SoloistDataDir()
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "ws.addr"), []byte("127.0.0.1"), 0o600)
	os.WriteFile(filepath.Join(dir, "ws.port"), []byte("4000"), 0o600)
	e.fail(exitTryLater, "service", "install")
}
