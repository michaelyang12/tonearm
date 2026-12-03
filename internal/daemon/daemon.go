// Package daemon is tonearm's long-running process: it supervises Soloist,
// records what plays and keeps the active station's queue filled.
package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/michaelyang12/tonearm/internal/config"
	"github.com/michaelyang12/tonearm/internal/fsutil"
	"github.com/michaelyang12/tonearm/internal/playlog"
	"github.com/michaelyang12/tonearm/internal/soloist"
	"github.com/michaelyang12/tonearm/internal/station"
	"github.com/michaelyang12/tonearm/internal/store"
)

// ErrRunning means another daemon holds the lock.
var ErrRunning = errors.New("another tonearm daemon is already running")

// RefillFunc asks for a station's next picks with at most budgetUSD.
type RefillFunc func(ctx context.Context, prompt string, budgetUSD float64) (station.Result, error)

// QueueFunc adds track URIs to Soloist's queue.
type QueueFunc func(ctx context.Context, uris []string) error

type Daemon struct {
	Paths config.Paths
	Cfg   config.Config
	DB    *store.DB
	// Output receives soloist's own log.
	Output io.Writer
	Logf   func(format string, args ...any)
	Now    func() time.Time

	// TrackLookup is AGENTS.md's "Finding a track" section; every refill
	// prompt carries it.
	TrackLookup string

	// Refill and Queue default to claude -p and the running Soloist; tests
	// replace them.
	Refill RefillFunc
	Queue  QueueFunc
	// Tick is how often the station is checked without an event (5s).
	Tick time.Duration
}

// TraceFile records every Soloist event as "<unix ms> <json>".
func TraceFile(p config.Paths) string { return filepath.Join(p.DataDir, "events.log") }

func (d *Daemon) defaults() {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Logf == nil {
		d.Logf = func(string, ...any) {}
	}
	if d.Tick == 0 {
		d.Tick = 5 * time.Second
	}
	if d.Queue == nil {
		d.Queue = func(ctx context.Context, uris []string) error {
			cmds := make([]soloist.Command, len(uris))
			for i, u := range uris {
				cmds[i] = soloist.Cmd("add_to_queue", "uri", u)
			}
			return soloist.Exec(ctx, d.Paths.SoloistDataDir(), cmds...)
		}
	}
	if d.Refill == nil {
		d.Refill = d.claudeRefill
	}
}

func (d *Daemon) claudeRefill(ctx context.Context, prompt string, budget float64) (station.Result, error) {
	bin, err := station.LocateClaude(d.Cfg.ClaudePath)
	if err != nil {
		return station.Result{}, err
	}
	r := station.Runner{
		Claude:    bin,
		Model:     d.Cfg.Model(),
		BudgetUSD: budget,
		Dir:       filepath.Join(d.Paths.DataDir, "refill"),
		Env:       os.Environ(),
	}
	return r.Run(ctx, prompt)
}

// Run holds the daemon lock and keeps Soloist running until ctx is done.
func (d *Daemon) Run(ctx context.Context, apiKey, soloistBin string) error {
	d.defaults()
	unlock, err := fsutil.Lock(ctx, d.Paths.DaemonLock(), 0)
	if errors.Is(err, fsutil.ErrLocked) {
		return ErrRunning
	}
	if err != nil {
		return err
	}
	defer unlock()
	if err := d.DB.CloseDanglingPlays(); err != nil {
		return err
	}
	trace, err := os.OpenFile(TraceFile(d.Paths), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer trace.Close()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	sup := &soloist.Supervisor{
		Binary:     soloistBin,
		DeviceName: d.Cfg.Device(),
		DataDir:    d.Paths.SoloistDataDir(),
		CacheDir:   d.Paths.SoloistCacheDir(),
		APIKey:     apiKey,
		Output:     d.Output,
		Logf:       d.Logf,
	}
	ready := make(chan string)
	supErr := make(chan error, 1)
	go func() { supErr <- sup.Run(ctx, ready) }()
	m := newManager(d)
	defer m.cancelRefill()
	d.Logf("tonearm daemon started; device %q", d.Cfg.Device())
	for {
		select {
		case <-ctx.Done():
			return <-supErr
		case err := <-supErr:
			return err
		case ep := <-ready:
			d.Logf("soloist is listening on %s", ep)
			if err := d.watch(ctx, ep, m, trace); err != nil && ctx.Err() == nil {
				d.Logf("lost the soloist connection: %v", err)
			}
		}
	}
}

// watch follows one Soloist connection until it closes. Events, the
// periodic station check and finished refills are handled on this one
// goroutine, so the tracker and manager need no locks.
func (d *Daemon) watch(ctx context.Context, ep string, m *manager, trace io.Writer) error {
	c, err := soloist.Dial(ctx, ep)
	if err != nil {
		return err
	}
	defer c.Close()
	tr := &playlog.Tracker{
		Sink:      d.DB,
		LogRemote: d.Cfg.LogRemotePlays,
		StationID: func() int64 {
			if st, err := d.DB.ActiveStation(); err == nil {
				return st.ID
			}
			return 0
		},
		Errorf: d.Logf,
	}
	tr.SetActive(c.Active())
	m.setConnected(c.Active())
	writeTrace(trace, d.Now(), c.Auth)
	if c.LoggedIn() {
		d.Logf("logged in to Spotify")
		c.Send(ctx, soloist.Cmd("get_queue", "limit", 0))
	} else {
		d.Logf("waiting for the Spotify login: soloist restores a stored one by itself; the first time, select %q in a Spotify app on this network", c.Auth.DeviceName)
	}
	tick := time.NewTicker(d.Tick)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			tr.Close(d.Now().UnixMilli())
			return nil
		case ev, ok := <-c.Events():
			if !ok {
				tr.Close(d.Now().UnixMilli())
				return c.Err()
			}
			now := d.Now()
			writeTrace(trace, now, ev)
			if e := tr.Handle(ev, now.UnixMilli()); e != nil && e.Play.StationID != 0 {
				d.Logf("%s: %s - %s (%s of %s)", e.Outcome, e.Play.Artist, e.Play.Name, clock(e.PlayedMS), clock(e.Play.DurationMS))
			}
			if ev.Type == soloist.EvAuthState && ev.LoggedIn != nil && *ev.LoggedIn {
				d.Logf("logged in to Spotify")
			}
			if m.onEvent(ev) {
				m.check(ctx)
			}
		case <-tick.C:
			if m.check(ctx) {
				// Keep the queue picture fresh while a station plays.
				c.Send(ctx, soloist.Cmd("get_queue", "limit", 0))
			}
		case r := <-m.done:
			m.finishRefill(r)
			m.check(ctx)
		}
	}
}

func writeTrace(w io.Writer, now time.Time, ev soloist.Event) {
	if len(ev.Raw) > 0 {
		fmt.Fprintf(w, "%d %s\n", now.UnixMilli(), ev.Raw)
	}
}

func clock(ms int64) string {
	s := max(ms, 0) / 1000
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}
