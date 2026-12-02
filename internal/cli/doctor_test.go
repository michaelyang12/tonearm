package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type doctorOut struct {
	Checks []check `json:"checks"`
}

func (d doctorOut) get(t *testing.T, name string) check {
	t.Helper()
	for _, c := range d.Checks {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("no %q check in %+v", name, d.Checks)
	return check{}
}

func TestDoctorHealthy(t *testing.T) {
	e := newCLI(t)
	e.healthy()
	var d doctorOut
	e.jsonOK(&d, "doctor")
	for _, name := range []string{"spindle", "soloist", "api key", "audio"} {
		if c := d.get(t, name); c.Status != statusOK {
			t.Errorf("%s = %+v, want ok", name, c)
		}
	}
	if c := d.get(t, "soloist"); !strings.Contains(c.Detail, "1.4.0.33") || !strings.Contains(c.Detail, "expires 2027-03-02") {
		t.Errorf("soloist detail = %q", c.Detail)
	}
	if c := d.get(t, "daemon"); c.Status != statusWarn || c.Fix != "tonearm daemon" {
		t.Errorf("daemon = %+v", c)
	}
}

func TestDoctorNeverPrintsTheKey(t *testing.T) {
	e := newCLI(t)
	e.healthy()
	out, errOut, _ := e.run("doctor", "--json")
	t.Setenv("SOLOIST_API_KEY", "env-secret")
	out2, errOut2, _ := e.run("doctor")
	for _, s := range []string{out, errOut, out2, errOut2} {
		if strings.Contains(s, "test-key") || strings.Contains(s, "env-secret") {
			t.Fatalf("doctor output contains the API key: %q", s)
		}
	}
}

func TestDoctorFailures(t *testing.T) {
	e := newCLI(t)
	e.script("pactl", `echo auto_null`)
	ej := e.fail(exitError, "doctor")
	if !strings.Contains(ej.Error, "spindle") || !strings.Contains(ej.Fix, "go install") {
		t.Errorf("first failure should be spindle with an install fix: %+v", ej)
	}
	var d doctorOut
	out, _, _ := e.run("doctor", "--json")
	if err := jsonUnmarshal(out, &d); err != nil {
		t.Fatal(err)
	}
	if c := d.get(t, "soloist"); c.Status != statusFail || !strings.Contains(c.Fix, "soloist_path") {
		t.Errorf("soloist = %+v", c)
	}
	if c := d.get(t, "api key"); c.Status != statusFail || !strings.Contains(c.Fix, "umask 077") {
		t.Errorf("api key = %+v", c)
	}
	if c := d.get(t, "audio"); c.Status != statusWarn {
		t.Errorf("audio = %+v", c)
	}
}

func TestDoctorRejectsReadableKeyFile(t *testing.T) {
	e := newCLI(t)
	e.healthy()
	e.apiKeyFile(0o644)
	ej := e.fail(exitError, "doctor")
	if !strings.Contains(ej.Error, "0600") || !strings.HasPrefix(ej.Fix, "chmod 600 ") {
		t.Errorf("got %+v", ej)
	}
}

func TestDoctorSoloistExpiry(t *testing.T) {
	e := newCLI(t)
	e.healthy()
	e.now = time.Date(2027, 2, 20, 0, 0, 0, 0, time.UTC)
	var d doctorOut
	e.jsonOK(&d, "doctor")
	if c := d.get(t, "soloist"); c.Status != statusWarn {
		t.Errorf("10 days before expiry: %+v", c)
	}
	e.now = time.Date(2027, 3, 3, 0, 0, 0, 0, time.UTC)
	e.fail(exitError, "doctor")
}

func TestDoctorExpiredBuildExitCode(t *testing.T) {
	e := newCLI(t)
	e.healthy()
	e.script("soloist", `exit 10`)
	out, _, _ := e.run("doctor", "--json")
	var d doctorOut
	if err := jsonUnmarshal(out, &d); err != nil {
		t.Fatal(err)
	}
	if c := d.get(t, "soloist"); c.Status != statusFail || !strings.Contains(c.Detail, "expired") {
		t.Errorf("soloist = %+v", c)
	}
}

func TestDoctorSeesRunningSoloist(t *testing.T) {
	e := newCLI(t)
	e.healthy()
	dir := e.paths.SoloistDataDir()
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "ws.addr"), []byte("127.0.0.1\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "ws.port"), []byte("40123\n"), 0o600)
	var d doctorOut
	e.jsonOK(&d, "doctor")
	if c := d.get(t, "daemon"); c.Status != statusOK || !strings.Contains(c.Detail, "127.0.0.1:40123") {
		t.Errorf("daemon = %+v", c)
	}
}

func TestConfigSetShowUnset(t *testing.T) {
	e := newCLI(t)
	e.ok("config", "set", "device_name", "kitchen")
	var l List[struct{ Key, Value, Source string }]
	e.jsonOK(&l, "config", "show")
	found := false
	for _, r := range l.Items {
		if r.Key == "device_name" {
			found = r.Value == "kitchen" && r.Source == "config.json"
		}
	}
	if !found {
		t.Errorf("config show = %+v", l.Items)
	}
	t.Setenv("TONEARM_DEVICE_NAME", "office")
	e.jsonOK(&l, "config", "show")
	for _, r := range l.Items {
		if r.Key == "device_name" && (r.Value != "office" || r.Source != "TONEARM_DEVICE_NAME") {
			t.Errorf("env override: %+v", r)
		}
	}
	e.ok("config", "unset", "device_name")
	e.fail(exitUsage, "config", "set", "nope", "x")
}
