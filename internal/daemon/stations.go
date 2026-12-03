package daemon

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/michaelyang12/tonearm/internal/soloist"
	"github.com/michaelyang12/tonearm/internal/station"
	"github.com/michaelyang12/tonearm/internal/store"
)

const (
	// lowWater: refill when fewer tracks than this that tonearm queued are
	// still coming up.
	lowWater = 3
	// refillCooldown spaces refills out, so a refill that queues nothing
	// cannot spin.
	refillCooldown = 30 * time.Second
)

// manager keeps the active station going. It runs on the watch goroutine;
// only the refill itself runs elsewhere and reports on done.
type manager struct {
	d *Daemon

	active      bool
	status      string
	pausedSince time.Time
	queued      int  // upcoming queue entries with source "queue"
	queueKnown  bool // a queue_changed has arrived on this connection

	job      *refillJob
	lastEnd  time.Time
	done     chan refillOutcome
	stopping map[int64]bool
}

type refillJob struct {
	stationID int64
	cancel    context.CancelFunc
}

type refillOutcome struct {
	stationID int64
	queued    int
	costUSD   float64
	err       error
}

func newManager(d *Daemon) *manager {
	return &manager{d: d, done: make(chan refillOutcome, 1)}
}

func (m *manager) setConnected(active bool) {
	m.active = active
	m.queueKnown = false
}

// onEvent updates what the manager knows; it reports whether the station
// should be checked now.
func (m *manager) onEvent(ev soloist.Event) bool {
	if ev.IsActive != nil {
		m.active = *ev.IsActive
	}
	if ev.Status != "" {
		m.setStatus(ev.Status)
	}
	switch ev.Type {
	case soloist.EvQueueChanged:
		n := 0
		for _, q := range ev.Upcoming {
			if q.Source == "queue" {
				n++
			}
		}
		m.queued, m.queueKnown = n, true
		return true
	case soloist.EvTrackChanged, soloist.EvPlaybackChanged, soloist.EvDeviceChanged, soloist.EvPlaybackState:
		return true
	}
	return false
}

func (m *manager) setStatus(s string) {
	m.status = s
	switch s {
	case "paused", "idle":
		if m.pausedSince.IsZero() {
			m.pausedSince = m.d.Now()
		}
	default:
		m.pausedSince = time.Time{}
	}
}

// check stops the station when it should end and starts a refill when its
// queue runs low. It reports whether a station is active.
func (m *manager) check(ctx context.Context) bool {
	st, err := m.d.DB.ActiveStation()
	if errors.Is(err, store.ErrNoStation) {
		m.cancelRefill()
		return false
	}
	if err != nil {
		m.d.Logf("reading the active station: %v", err)
		return false
	}
	if m.job != nil && m.job.stationID != st.ID {
		m.cancelRefill()
	}
	state, err := m.state(st)
	if err != nil {
		m.d.Logf("reading station %d: %v", st.ID, err)
		return true
	}
	if stop, reason := station.ShouldStop(state); stop {
		if ok, err := m.d.DB.StopStation(st.ID, reason); err != nil {
			m.d.Logf("stopping station %q: %v", st.Name, err)
		} else if ok {
			m.d.Logf("station %q stopped: %s", st.Name, reason)
		}
		m.cancelRefill()
		return false
	}
	if m.job != nil || !m.active || !m.queueKnown || m.queued >= lowWater {
		return true
	}
	if !m.lastEnd.IsZero() && m.d.Now().Sub(m.lastEnd) < refillCooldown {
		return true
	}
	budget := station.RefillBudget(state, m.d.Cfg.RefillBudget())
	if budget < station.MinRefillUSD {
		return true
	}
	m.startRefill(ctx, st, budget)
	return true
}

func (m *manager) state(st store.Station) (station.State, error) {
	now := m.d.Now()
	s := station.State{
		Now:            now,
		StartedAt:      time.UnixMilli(st.StartedAt),
		EndsAt:         time.UnixMilli(st.EndsAt),
		BudgetUSD:      st.BudgetUSD,
		DailyBudgetUSD: m.d.Cfg.DailyBudget(),
		Active:         m.active,
		Status:         m.status,
		PausedSince:    m.pausedSince,
	}
	var err error
	if s.SpentUSD, err = m.d.DB.StationSpend(st.ID); err != nil {
		return s, err
	}
	y, mo, d := now.Date()
	if s.DailySpentUSD, err = m.d.DB.SpendSince(time.Date(y, mo, d, 0, 0, 0, 0, now.Location())); err != nil {
		return s, err
	}
	if s.SkipStreak, err = m.d.DB.SkipStreak(st.ID); err != nil {
		return s, err
	}
	s.FailedRefillStreak, err = m.d.DB.FailedRefillStreak(st.ID)
	return s, err
}

func (m *manager) startRefill(parent context.Context, st store.Station, budget float64) {
	ctx, cancel := context.WithCancel(parent)
	m.job = &refillJob{stationID: st.ID, cancel: cancel}
	m.d.Logf("station %q: queue low (%d left), asking for %d more (budget $%.2f)", st.Name, m.queued, station.RefillSize, budget)
	go func() {
		m.done <- m.runRefill(ctx, st, budget)
	}()
}

func (m *manager) cancelRefill() {
	if m.job != nil {
		m.job.cancel()
	}
}

func (m *manager) finishRefill(r refillOutcome) {
	m.job = nil
	m.lastEnd = m.d.Now()
	switch {
	case errors.Is(r.err, context.Canceled):
		m.d.Logf("refill for station %d cancelled", r.stationID)
	case r.err != nil:
		m.d.Logf("refill for station %d failed ($%.2f): %v", r.stationID, r.costUSD, r.err)
	default:
		m.d.Logf("refill for station %d queued %d tracks ($%.2f)", r.stationID, r.queued, r.costUSD)
		// Count them now; queue_changed confirms shortly.
		m.queued += r.queued
	}
}

// runRefill runs on its own goroutine. It touches only the database and
// Soloist, never the manager's fields.
func (m *manager) runRefill(ctx context.Context, st store.Station, budget float64) refillOutcome {
	out := refillOutcome{stationID: st.ID}
	db := m.d.DB
	id, err := db.BeginRefill(st.ID)
	if err != nil {
		out.err = err
		return out
	}
	end := func() refillOutcome {
		msg := ""
		if out.err != nil {
			msg = out.err.Error()
			if errors.Is(out.err, context.Canceled) {
				msg = "cancelled"
			}
		}
		if err := db.EndRefill(id, out.costUSD, out.queued, msg); err != nil {
			m.d.Logf("recording refill %d: %v", id, err)
		}
		return out
	}
	spec, err := station.Parse([]byte(st.Spec))
	if err != nil {
		out.err = err
		return end()
	}
	plays, _, err := db.History(store.HistoryQuery{StationID: st.ID, Limit: 40})
	if err != nil {
		out.err = err
		return end()
	}
	slices.Reverse(plays)
	pending, err := db.PendingQueued(st.ID)
	if err != nil {
		out.err = err
		return end()
	}
	used, err := db.StationURIs(st.ID)
	if err != nil {
		out.err = err
		return end()
	}
	pendingURIs := make([]string, len(pending))
	recent := make([]string, 0, len(plays)+len(pending))
	for _, p := range plays {
		recent = append(recent, p.Artist)
	}
	for i, q := range pending {
		pendingURIs[i] = q.URI
		recent = append(recent, q.Artist)
	}
	prompt := station.Prompt(spec, station.History{Plays: plays, Pending: pendingURIs, Used: len(used)}, station.RefillSize, m.d.TrackLookup)
	res, err := m.d.Refill(ctx, prompt, budget)
	out.costUSD = res.CostUSD
	if err != nil {
		out.err = err
		return end()
	}
	kept, dropped := station.Filter(res.Picks, used, recent, spec.Rules)
	if len(dropped) > 0 {
		m.d.Logf("refill for station %d dropped %d picks: %s", st.ID, len(dropped), strings.Join(dropped, "; "))
	}
	if len(kept) == 0 {
		out.err = fmt.Errorf("no usable picks (%d proposed)", len(res.Picks))
		return end()
	}
	// The station may have been stopped or replaced while claude ran.
	if cur, err := db.ActiveStation(); err != nil || cur.ID != st.ID {
		out.err = context.Canceled
		return end()
	}
	uris := make([]string, len(kept))
	items := make([]store.Queued, len(kept))
	for i, p := range kept {
		uris[i] = p.URI
		items[i] = store.Queued{URI: p.URI, Artist: p.Artist}
	}
	if err := m.d.Queue(ctx, uris); err != nil {
		out.err = fmt.Errorf("queueing picks: %w", err)
		return end()
	}
	if err := db.RecordQueued(items, "refill", st.ID); err != nil {
		m.d.Logf("recording queued tracks: %v", err)
	}
	out.queued = len(kept)
	return end()
}
