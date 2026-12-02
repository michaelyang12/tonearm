package cli

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/michaelyang12/tonearm/internal/config"
	"github.com/michaelyang12/tonearm/internal/soloist"
	"github.com/michaelyang12/tonearm/internal/station"
)

type checkStatus string

const (
	statusOK   checkStatus = "ok"
	statusWarn checkStatus = "warn"
	statusFail checkStatus = "fail"
)

type check struct {
	Name   string      `json:"name"`
	Status checkStatus `json:"status"`
	Detail string      `json:"detail"`
	Fix    string      `json:"fix,omitempty"`
}

// expiryWarning is how close to expiry a Soloist build gets flagged.
const expiryWarning = 14 * 24 * time.Hour

func (a *app) doctorCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check spindle, the Soloist binary and key, audio output and the daemon",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := a.config()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			checks := []check{
				a.checkSpindle(ctx),
				a.checkSoloist(ctx, cfg),
				a.checkAPIKey(),
				checkClaude(cfg),
				checkAudio(ctx),
				a.checkDaemon(),
			}
			if a.jsonOut {
				if err := a.writeJSON(map[string]any{"checks": checks}); err != nil {
					return err
				}
			} else {
				rows := make([][]string, 0, len(checks))
				for _, c := range checks {
					rows = append(rows, []string{string(c.Status), c.Name, c.Detail})
				}
				a.printTable([]string{"STATUS", "CHECK", "DETAIL"}, rows)
			}
			for _, c := range checks {
				if c.Status == statusFail {
					return &cliError{err: fmt.Errorf("%w: %s: %s", errChecksFailed, c.Name, c.Detail), fix: c.Fix, code: exitError}
				}
			}
			return nil
		},
	}
}

func (a *app) checkSpindle(ctx context.Context) check {
	c := check{Name: "spindle"}
	sp, err := a.spindle()
	if err == nil {
		var v string
		if v, err = sp.Version(ctx); err == nil {
			c.Status, c.Detail = statusOK, v
			return c
		}
	}
	e := explain(err)
	c.Status, c.Detail, c.Fix = statusFail, e.Error, e.Fix
	return c
}

func (a *app) checkSoloist(ctx context.Context, cfg config.Config) check {
	c := check{Name: "soloist"}
	fail := func(err error) check {
		e := explain(err)
		c.Status, c.Detail, c.Fix = statusFail, e.Error, e.Fix
		if c.Fix == "" {
			c.Fix = soloist.DownloadsURL
		}
		return c
	}
	path, err := soloist.Locate(cfg.SoloistPath, a.paths.DefaultSoloistPath())
	if err != nil {
		return fail(err)
	}
	b, err := soloist.Version(ctx, path)
	if err != nil {
		return fail(err)
	}
	c.Status, c.Detail = statusOK, fmt.Sprintf("%s at %s", b.Version, path)
	if b.Expires.IsZero() {
		return c
	}
	left := b.Expires.Sub(a.now())
	switch {
	case left <= 0:
		c.Status, c.Fix = statusFail, soloist.DownloadsURL
		c.Detail += fmt.Sprintf("; expired %s", b.Expires.Format(time.DateOnly))
	case left < expiryWarning:
		c.Status, c.Fix = statusWarn, soloist.DownloadsURL
		c.Detail += fmt.Sprintf("; expires %s, download a newer build", b.Expires.Format(time.DateOnly))
	default:
		c.Detail += fmt.Sprintf("; expires %s", b.Expires.Format(time.DateOnly))
	}
	return c
}

func (a *app) checkAPIKey() check {
	c := check{Name: "api key"}
	src, err := config.APIKeySource(a.paths)
	if err != nil {
		e := explain(err)
		c.Status, c.Detail, c.Fix = statusFail, e.Error, e.Fix
		return c
	}
	c.Status = statusOK
	if src == "env" {
		c.Detail = "from " + config.APIKeyEnv
	} else {
		c.Detail = a.paths.APIKeyFile() + " (mode 0600)"
	}
	return c
}

// checkAudio reports PipeWire/PulseAudio's default output on Linux. A dummy
// sink means Soloist would play into silence.
func checkAudio(ctx context.Context) check {
	c := check{Name: "audio"}
	if runtime.GOOS != "linux" {
		c.Status, c.Detail = statusOK, "system default output"
		return c
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "pactl", "get-default-sink").Output()
	if err != nil {
		c.Status, c.Detail = statusWarn, "could not ask pactl for the default output: "+err.Error()
		return c
	}
	sink := strings.TrimSpace(string(out))
	switch {
	case sink == "" || sink == "auto_null":
		c.Status, c.Detail = statusWarn, "no real audio output (default sink is "+cmpOr(sink, "unset")+")"
		c.Fix = "connect a speaker, e.g. bluetoothctl connect <MAC>"
	default:
		c.Status, c.Detail = statusOK, sink
	}
	return c
}

func (a *app) checkDaemon() check {
	c := check{Name: "daemon"}
	ep, err := soloist.Endpoint(a.paths.SoloistDataDir())
	if errors.Is(err, soloist.ErrNotRunning) {
		c.Status, c.Detail, c.Fix = statusWarn, "not running", "tonearm daemon"
		return c
	}
	if err != nil {
		c.Status, c.Detail = statusFail, err.Error()
		return c
	}
	c.Status, c.Detail = statusOK, "soloist WebSocket at "+ep
	return c
}

func cmpOr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// checkClaude only warns: playing music works without it; station refills
// do not.
func checkClaude(cfg config.Config) check {
	c := check{Name: "claude"}
	p, err := station.LocateClaude(cfg.ClaudePath)
	if err != nil {
		c.Status, c.Detail = statusWarn, "not found: stations cannot refill"
		c.Fix = "tonearm config set claude_path <path to claude>"
		return c
	}
	c.Status, c.Detail = statusOK, fmt.Sprintf("%s (refills use %s, up to $%.2f each)", p, cfg.Model(), cfg.RefillBudget())
	return c
}
