package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/michaelyang12/tonearm/internal/config"
	"github.com/michaelyang12/tonearm/internal/fsutil"
	"github.com/michaelyang12/tonearm/internal/soloist"
)

// traceFile records every Soloist event as "<unix ms> <json>", like
// soloist ctl trace, for debugging.
func traceFile(p config.Paths) string { return filepath.Join(p.DataDir, "events.log") }

func (a *app) daemonCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "daemon",
		Short: "Run Soloist as a Spotify Connect device and keep stations going (runs until stopped)",
		Long: `Starts Soloist with the API key, restarts it if it dies, records what plays,
and refills the active station. Stop it with Ctrl-C, or systemctl --user stop
tonearm when installed as a service. Only one daemon runs at a time.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.runDaemon(cmd.Context())
		},
	}
}

func (a *app) runDaemon(ctx context.Context) error {
	unlock, err := fsutil.Lock(ctx, a.paths.DaemonLock(), 0)
	if errors.Is(err, fsutil.ErrLocked) {
		return withFix(errors.New("another tonearm daemon is already running"), "tonearm doctor", "", exitTryLater)
	}
	if err != nil {
		return err
	}
	defer unlock()
	cfg, err := a.config()
	if err != nil {
		return err
	}
	bin, err := soloist.Locate(cfg.SoloistPath, a.paths.DefaultSoloistPath())
	if err != nil {
		return err
	}
	key, err := config.APIKey(a.paths)
	if err != nil {
		return err
	}
	trace, err := os.OpenFile(traceFile(a.paths), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer trace.Close()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	sup := &soloist.Supervisor{
		Binary:     bin,
		DeviceName: cfg.Device(),
		DataDir:    a.paths.SoloistDataDir(),
		CacheDir:   a.paths.SoloistCacheDir(),
		APIKey:     key,
		Output:     a.stderr,
		Logf:       a.logf,
	}
	ready := make(chan string)
	supErr := make(chan error, 1)
	go func() { supErr <- sup.Run(ctx, ready) }()
	a.logf("tonearm daemon started; device %q (select it once in a Spotify app to log in)", cfg.Device())
	for {
		select {
		case <-ctx.Done():
			return <-supErr
		case err := <-supErr:
			return err
		case ep := <-ready:
			a.logf("soloist is listening on %s", ep)
			if err := a.watch(ctx, ep, trace); err != nil && ctx.Err() == nil {
				a.logf("lost the soloist connection: %v", err)
			}
		}
	}
}

// watch follows one soloist connection until it closes.
func (a *app) watch(ctx context.Context, ep string, trace *os.File) error {
	c, err := soloist.Dial(ctx, ep)
	if err != nil {
		return err
	}
	defer c.Close()
	if !c.LoggedIn() {
		a.logf("waiting for the Spotify login: soloist restores a stored one by itself; the first time, select %q in a Spotify app on this network", c.Auth.DeviceName)
	}
	a.traceEvent(trace, c.Auth)
	for ev := range c.Events() {
		a.traceEvent(trace, ev)
		if ev.Type == soloist.EvAuthState && ev.LoggedIn != nil && *ev.LoggedIn {
			a.logf("logged in to Spotify")
		}
	}
	return c.Err()
}

func (a *app) traceEvent(f *os.File, ev soloist.Event) {
	if len(ev.Raw) == 0 {
		return
	}
	fmt.Fprintf(f, "%d %s\n", a.now().UnixMilli(), ev.Raw)
}

func (a *app) logf(format string, args ...any) {
	fmt.Fprintf(a.stderr, "%s tonearm: %s\n", a.now().Format(time.TimeOnly), fmt.Sprintf(format, args...))
}
