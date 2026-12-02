package daemon

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/michaelyang12/tonearm/internal/config"
	"github.com/michaelyang12/tonearm/internal/fakesoloist"
	"github.com/michaelyang12/tonearm/internal/station"
	"github.com/michaelyang12/tonearm/internal/store"
)

func uri(c string) string { return "spotify:track:" + strings.Repeat(c, 22) }

// testClock is a settable time source shared by the daemon and the store.
type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) Now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *testClock) Add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }
func newClock() *testClock {
	return &testClock{t: time.Date(2026, 12, 2, 20, 0, 0, 0, time.Local)}
}

type harness struct {
	t      *testing.T
	d      *Daemon
	db     *store.DB
	srv    *fakesoloist.Server
	clk    *testClock
	cancel context.CancelFunc
	done   chan error

	mu      sync.Mutex
	prompts []string
}

func newHarness(t *testing.T, refill RefillFunc) *harness {
	t.Helper()
	root := t.TempDir()
	paths := config.Paths{ConfigDir: filepath.Join(root, "c"), DataDir: filepath.Join(root, "d"), CacheDir: filepath.Join(root, "x")}
	db, err := store.Open(paths.DBFile())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	clk := newClock()
	db.Now = clk.Now
	h := &harness{t: t, db: db, clk: clk, srv: fakesoloist.Start(t, paths.SoloistDataDir())}
	h.d = &Daemon{
		Paths: paths, DB: db, Now: clk.Now, Tick: 20 * time.Millisecond,
		Logf: func(f string, a ...any) { t.Logf(f, a...) },
	}
	h.d.Refill = func(ctx context.Context, prompt string, budget float64) (station.Result, error) {
		h.mu.Lock()
		h.prompts = append(h.prompts, prompt)
		h.mu.Unlock()
		return refill(ctx, prompt, budget)
	}
	h.d.defaults()
	return h
}

func (h *harness) start() {
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	h.done = make(chan error, 1)
	m := newManager(h.d)
	go func() { h.done <- h.d.watch(ctx, h.srv.Endpoint(), m, io.Discard) }()
	h.t.Cleanup(func() { cancel(); <-h.done })
	waitFor(h.t, "the daemon to connect", func() bool { return h.srv.Clients() > 0 })
}

func (h *harness) station(budget float64) store.Station {
	spec := `{"name":"Haze","brief":"smoky","seed_tracks":["` + uri("s") + `"],"rules":{"artist_gap":1}}`
	st, err := h.db.StartStation("Haze", spec, h.clk.Now().Add(4*time.Hour), budget)
	if err != nil {
		h.t.Fatal(err)
	}
	return st
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func picks(ps ...station.Pick) RefillFunc {
	return func(context.Context, string, float64) (station.Result, error) {
		return station.Result{Picks: ps, CostUSD: 0.10}, nil
	}
}

func TestLowQueueTriggersRefillAndQueuesFilteredPicks(t *testing.T) {
	h := newHarness(t, picks(
		station.Pick{URI: uri("a"), Artist: "A", Title: "1"},
		station.Pick{URI: uri("s"), Artist: "Seed", Title: "already used"},
		station.Pick{URI: uri("b"), Artist: "B", Title: "2"},
		station.Pick{URI: uri("c"), Artist: "B", Title: "same artist too soon"},
	))
	st := h.station(2)
	h.db.RecordQueued([]store.Queued{{URI: uri("s"), Artist: "Seed"}}, "seed", st.ID)
	h.start()
	waitFor(t, "refill to queue", func() bool { return len(h.srv.Upcoming()) == 2 })
	if got := h.srv.Upcoming(); got[0] != uri("a") || got[1] != uri("b") {
		t.Errorf("queued %v", got)
	}
	waitFor(t, "refill recorded", func() bool {
		rs, _ := h.db.Refills(st.ID)
		return len(rs) == 1 && rs[0].EndedAt != 0
	})
	rs, _ := h.db.Refills(st.ID)
	if rs[0].Queued != 2 || rs[0].CostUSD != 0.10 || rs[0].Error != "" {
		t.Errorf("refill = %+v", rs[0])
	}
	pending, _ := h.db.PendingQueued(st.ID)
	if len(pending) != 3 || pending[1].Artist != "A" {
		t.Errorf("pending = %+v", pending)
	}
	h.mu.Lock()
	prompt := h.prompts[0]
	h.mu.Unlock()
	if !strings.Contains(prompt, "smoky") || !strings.Contains(prompt, uri("s")) {
		t.Errorf("prompt lacks the brief or the pending seed:\n%s", prompt)
	}
}

func TestNoRefillWhileQueueIsFull(t *testing.T) {
	h := newHarness(t, picks(station.Pick{URI: uri("a"), Artist: "A", Title: "1"}))
	h.station(2)
	// Fill the fake's queue before the daemon connects.
	h.d.Queue(context.Background(), []string{uri("x"), uri("y"), uri("z")})
	h.start()
	time.Sleep(200 * time.Millisecond)
	h.mu.Lock()
	n := len(h.prompts)
	h.mu.Unlock()
	if n != 0 {
		t.Errorf("refilled %d times with 3 tracks queued", n)
	}
	h.srv.PopQueue()
	waitFor(t, "refill after the queue drops below 3", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return len(h.prompts) == 1
	})
}

func TestStationStopsWhenPlaybackMovesAway(t *testing.T) {
	h := newHarness(t, picks())
	st := h.station(2)
	h.d.Queue(context.Background(), []string{uri("x"), uri("y"), uri("z")})
	h.start()
	time.Sleep(50 * time.Millisecond)
	h.clk.Add(2 * time.Minute) // past the start grace
	h.srv.Emit(map[string]any{"type": "device_changed", "is_active": false, "device_name": "tonearm"})
	waitFor(t, "auto-stop", func() bool {
		s, _ := h.db.Station(st.ID)
		return !s.Active()
	})
	s, _ := h.db.Station(st.ID)
	if s.StopReason != "playback moved to another device" {
		t.Errorf("reason = %q", s.StopReason)
	}
}

func TestStationStopsWhenBudgetSpent(t *testing.T) {
	h := newHarness(t, func(context.Context, string, float64) (station.Result, error) {
		return station.Result{Picks: []station.Pick{{URI: uri("a"), Artist: "A", Title: "1"}}, CostUSD: 0.50}, nil
	})
	st := h.station(0.5)
	h.start()
	waitFor(t, "budget stop", func() bool {
		s, _ := h.db.Station(st.ID)
		return !s.Active()
	})
	s, _ := h.db.Station(st.ID)
	if !strings.Contains(s.StopReason, "budget") {
		t.Errorf("reason = %q", s.StopReason)
	}
	rs, _ := h.db.Refills(st.ID)
	if len(rs) != 1 {
		t.Errorf("refills after the budget ran out: %d", len(rs))
	}
}

func TestStoppingStationCancelsRefillInFlight(t *testing.T) {
	started := make(chan struct{})
	h := newHarness(t, func(ctx context.Context, _ string, _ float64) (station.Result, error) {
		close(started)
		<-ctx.Done()
		return station.Result{}, ctx.Err()
	})
	st := h.station(2)
	h.start()
	<-started
	if ok, _ := h.db.StopStation(st.ID, "stopped by the user"); !ok {
		t.Fatal("could not stop")
	}
	waitFor(t, "cancelled refill recorded", func() bool {
		rs, _ := h.db.Refills(st.ID)
		return len(rs) == 1 && rs[0].Error == "cancelled"
	})
	if got := h.srv.Upcoming(); len(got) != 0 {
		t.Errorf("queued after stop: %v", got)
	}
}

func TestPlaysAreLoggedAgainstTheStation(t *testing.T) {
	h := newHarness(t, picks())
	st := h.station(2)
	h.d.Queue(context.Background(), []string{uri("x"), uri("y"), uri("z")})
	h.start()
	item := func(u string) map[string]any {
		return map[string]any{"uri": u, "entity_type": "track", "decorations": map[string]any{
			"identity": map[string]any{"name": "Song"}, "playback": map[string]any{"duration_ms": 200000},
			"creators": []any{map[string]any{"entity": map[string]any{"uri": "spotify:artist:z", "decorations": map[string]any{"identity": map[string]any{"name": "Artist"}}}}}}}
	}
	now := h.clk.Now().UnixMilli()
	h.srv.Emit(map[string]any{"type": "track_changed", "item": item(uri("x"))})
	h.srv.Emit(map[string]any{"type": "position_sync", "position": map[string]any{"position_ms": 0, "timestamp_ms": now, "speed": 1.0}})
	time.Sleep(50 * time.Millisecond)
	h.clk.Add(30 * time.Second)
	h.srv.Emit(map[string]any{"type": "track_changed", "item": item(uri("y"))})
	waitFor(t, "a skipped play and the next one", func() bool {
		ps, _, _ := h.db.History(store.HistoryQuery{StationID: st.ID})
		return len(ps) == 2 && ps[1].Outcome == store.OutcomeSkipped
	})
	ps, _, _ := h.db.History(store.HistoryQuery{StationID: st.ID})
	if len(ps) != 2 || ps[1].Artist != "Artist" || ps[1].PlayedMS < 29_000 {
		t.Errorf("plays = %+v", ps)
	}
}
