// Package playlog turns Soloist's event stream into a log of plays, each
// ending as completed, skipped or stopped.
package playlog

import (
	"github.com/michaelyang12/tonearm/internal/soloist"
	"github.com/michaelyang12/tonearm/internal/store"
)

// Sink stores plays; *store.DB implements it.
type Sink interface {
	StartPlay(p store.Play) (int64, error)
	EndPlay(id, endedAt, playedMS int64, outcome string) error
}

// Ended describes a play the tracker just closed.
type Ended struct {
	Play     store.Play
	PlayedMS int64
	Outcome  string
}

// Tracker follows one Soloist connection. It is not safe for concurrent use.
type Tracker struct {
	Sink Sink
	// LogRemote records plays while another device of the account is the
	// active one, when Soloist reports them.
	LogRemote bool
	// StationID returns the active station's ID (0 for none) when a play
	// starts.
	StationID func() int64
	// Errorf reports storage errors; playback goes on regardless.
	Errorf func(format string, args ...any)

	active bool
	pos    soloist.Position
	cur    *current
}

type current struct {
	id     int64
	play   store.Play
	maxPos int64
}

// Outcome classifies a finished play: completed when it got close enough
// to the end (within 10s, or past 90% for short tracks), skipped otherwise.
// Without a known duration, a minute of listening counts as completed.
func Outcome(playedMS, durationMS int64) string {
	if durationMS <= 0 {
		if playedMS >= 60_000 {
			return store.OutcomeCompleted
		}
		return store.OutcomeSkipped
	}
	if playedMS >= min(durationMS-10_000, durationMS*9/10) {
		return store.OutcomeCompleted
	}
	return store.OutcomeSkipped
}

// SetActive seeds whether Soloist is the active device (from auth_state on
// connect).
func (t *Tracker) SetActive(active bool) { t.active = active }

// Handle applies one event at unix time nowMS and returns the play it
// closed, if any.
func (t *Tracker) Handle(ev soloist.Event, nowMS int64) *Ended {
	t.observe(nowMS)
	var ended *Ended
	if ev.IsActive != nil && *ev.IsActive != t.active {
		t.active = *ev.IsActive
		if !t.recording() {
			ended = t.finish(nowMS, store.OutcomeStopped)
		}
	}
	switch ev.Type {
	case soloist.EvTrackChanged:
		if ev.Item != nil {
			if e := t.change(*ev.Item, nowMS, true); e != nil {
				ended = e
			}
		}
	case soloist.EvPlaybackState:
		if ev.Position != nil {
			t.pos = *ev.Position
		}
		if ev.Item != nil && ev.Item.URI != "" {
			if e := t.change(*ev.Item, nowMS, false); e != nil {
				ended = e
			}
		}
		if ev.Status == "idle" {
			if e := t.finish(nowMS, ""); e != nil {
				ended = e
			}
		}
	case soloist.EvPositionSync:
		if ev.Position != nil {
			t.pos = *ev.Position
		}
	case soloist.EvPlaybackChanged:
		if ev.Status == "idle" {
			if e := t.finish(nowMS, ""); e != nil {
				ended = e
			}
		}
	case soloist.EvAuthState:
		if ev.LoggedIn != nil && !*ev.LoggedIn {
			if e := t.finish(nowMS, store.OutcomeStopped); e != nil {
				ended = e
			}
		}
	}
	t.observe(nowMS)
	return ended
}

// Close ends the current play as stopped, e.g. when the connection drops.
func (t *Tracker) Close(nowMS int64) *Ended {
	t.observe(nowMS)
	return t.finish(nowMS, store.OutcomeStopped)
}

func (t *Tracker) recording() bool { return t.active || t.LogRemote }

// observe advances the furthest position reached by the current play.
// It runs before a new anchor replaces the old one, so a position_sync for
// the next track never erases how far this one got.
func (t *Tracker) observe(nowMS int64) {
	if t.cur == nil {
		return
	}
	p := t.pos.At(nowMS)
	if d := t.cur.play.DurationMS; d > 0 {
		p = min(p, d)
	}
	t.cur.maxPos = max(t.cur.maxPos, p)
}

// change starts a play of item. A snapshot naming the current track is
// not a change; a track_changed for it is (repeat one).
func (t *Tracker) change(item soloist.Entity, nowMS int64, explicit bool) *Ended {
	if t.cur != nil && t.cur.play.URI == item.URI && !explicit {
		return nil
	}
	ended := t.finish(nowMS, "")
	if item.URI == "" || !t.recording() {
		return ended
	}
	artist, artistURI := item.Artist()
	p := store.Play{
		URI: item.URI, Name: item.Name(), Artist: artist, ArtistURI: artistURI,
		Album: item.Album(), DurationMS: item.DurationMS(), StartedAt: nowMS,
	}
	if t.StationID != nil {
		p.StationID = t.StationID()
	}
	id, err := t.Sink.StartPlay(p)
	if err != nil {
		t.errorf("recording a play: %v", err)
		return ended
	}
	// The anchor still describes the previous track until a position_sync
	// for this one arrives; start from zero.
	t.pos = soloist.Position{TimestampMS: nowMS, Speed: t.pos.Speed}
	t.cur = &current{id: id, play: p}
	return ended
}

// finish closes the current play. An empty outcome is decided by how far
// it got.
func (t *Tracker) finish(nowMS int64, outcome string) *Ended {
	if t.cur == nil {
		return nil
	}
	c := t.cur
	t.cur = nil
	if outcome == "" || (outcome == store.OutcomeStopped && Outcome(c.maxPos, c.play.DurationMS) == store.OutcomeCompleted) {
		outcome = Outcome(c.maxPos, c.play.DurationMS)
	}
	if err := t.Sink.EndPlay(c.id, nowMS, c.maxPos, outcome); err != nil {
		t.errorf("recording a play: %v", err)
	}
	return &Ended{Play: c.play, PlayedMS: c.maxPos, Outcome: outcome}
}

func (t *Tracker) errorf(format string, args ...any) {
	if t.Errorf != nil {
		t.Errorf(format, args...)
	}
}
