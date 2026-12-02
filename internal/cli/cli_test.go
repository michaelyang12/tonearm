package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelyang12/tonearm/internal/config"
)

// cliEnv runs tonearm in-process with temp paths and fake binaries on PATH.
type cliEnv struct {
	t     *testing.T
	paths config.Paths
	bin   string
	now   time.Time
}

func newCLI(t *testing.T) *cliEnv {
	t.Helper()
	root := t.TempDir()
	e := &cliEnv{
		t: t,
		paths: config.Paths{
			ConfigDir: filepath.Join(root, "config"),
			DataDir:   filepath.Join(root, "data"),
			CacheDir:  filepath.Join(root, "cache"),
		},
		bin: filepath.Join(root, "bin"),
		now: time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC),
	}
	if err := os.MkdirAll(e.bin, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", e.bin)
	for _, k := range config.Keys {
		t.Setenv(k.Env, "")
	}
	t.Setenv(config.APIKeyEnv, "")
	return e
}

// script puts an executable shell script named name on PATH.
func (e *cliEnv) script(name, body string) {
	e.t.Helper()
	path := filepath.Join(e.bin, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		e.t.Fatal(err)
	}
}

// healthy installs fakes for a working setup.
func (e *cliEnv) healthy() {
	e.script("spindle", `[ "$1" = --version ] && echo "spindle version v1.2.3"`)
	e.script("soloist", `[ "$1" = --version ] && echo "soloist 1.4.0.33 build 1796213020 (20261202) (gcedbef4d51) (linux/x86_64)"`)
	e.script("pactl", `echo bluez_output.60_F4_3A_BC_55_94.1`)
	e.apiKeyFile(0o600)
}

func (e *cliEnv) apiKeyFile(mode os.FileMode) {
	e.t.Helper()
	if err := os.MkdirAll(e.paths.ConfigDir, 0o700); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(e.paths.APIKeyFile(), []byte("test-key\n"), mode); err != nil {
		e.t.Fatal(err)
	}
	if err := os.Chmod(e.paths.APIKeyFile(), mode); err != nil {
		e.t.Fatal(err)
	}
}

func (e *cliEnv) run(args ...string) (stdout, stderr string, code int) {
	e.t.Helper()
	var out, errb bytes.Buffer
	a := &app{paths: e.paths, stdin: strings.NewReader(""), stdout: &out, stderr: &errb, now: func() time.Time { return e.now }}
	code = a.run(context.Background(), args)
	return out.String(), errb.String(), code
}

func (e *cliEnv) ok(args ...string) string {
	e.t.Helper()
	out, errOut, code := e.run(args...)
	if code != 0 {
		e.t.Fatalf("tonearm %s: exit %d\nstdout: %s\nstderr: %s", strings.Join(args, " "), code, out, errOut)
	}
	return out
}

// fail runs a command expected to fail with code and returns its JSON error.
func (e *cliEnv) fail(code int, args ...string) errorJSON {
	e.t.Helper()
	out, errOut, got := e.run(append(args, "--json")...)
	if got != code {
		e.t.Fatalf("tonearm %s: exit %d, want %d\nstdout: %s\nstderr: %s", strings.Join(args, " "), got, code, out, errOut)
	}
	var ej errorJSON
	if err := json.Unmarshal([]byte(errOut), &ej); err != nil {
		e.t.Fatalf("stderr is not a JSON error: %q", errOut)
	}
	return ej
}

func (e *cliEnv) jsonOK(v any, args ...string) {
	e.t.Helper()
	out := e.ok(append(args, "--json")...)
	if err := json.Unmarshal([]byte(out), v); err != nil {
		e.t.Fatalf("tonearm %s: bad JSON %q: %v", strings.Join(args, " "), out, err)
	}
}

func TestFlagsBeforeCommandAreRefused(t *testing.T) {
	e := newCLI(t)
	_, errOut, code := e.run("--json", "doctor")
	var ej errorJSON
	if code != exitUsage || jsonUnmarshal(errOut, &ej) != nil || ej.Fix != "tonearm doctor --json" {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

func TestUnknownCommandIsUsageError(t *testing.T) {
	e := newCLI(t)
	e.fail(exitUsage, "bogus")
	e.fail(exitUsage, "config", "bogus")
}

func TestHelpTopicsPrintDocs(t *testing.T) {
	e := newCLI(t)
	var out bytes.Buffer
	a := &app{paths: e.paths, stdout: &out, stderr: &out, now: time.Now, docs: Docs{Agents: "AGENTS TEXT", Skill: "SKILL TEXT"}}
	if a.run(context.Background(), []string{"help", "agents"}) != 0 || !strings.Contains(out.String(), "AGENTS TEXT") {
		t.Errorf("help agents printed %q", out.String())
	}
}

func jsonUnmarshal(s string, v any) error { return json.Unmarshal([]byte(s), v) }
