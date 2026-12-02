package playlog

import (
	"testing"

	"github.com/michaelyang12/tonearm/internal/soloist"
	"github.com/michaelyang12/tonearm/internal/store"
)

type memSink struct {
	plays []store.Play
}

func (m *memSink) StartPlay(p store.Play) (int64, error) {
	p.ID = int64(len(m.plays) + 1)
	p.Outcome = store.OutcomePlaying
	m.plays = append(m.plays, p)
	return p.ID, nil
}

func (m *memSink) EndPlay(id, endedAt, playedMS int64, outcome string) error {
	p := &m.plays[id-1]
	p.EndedAt, p.PlayedMS, p.Outcome = endedAt, playedMS, outcome
	return nil
}

func track(uri string, durMS int64) *soloist.Entity {
	var e soloist.Entity
	e.URI = uri
	e.Decorations.Playback = &struct {
		DurationMS     int64    `json:"duration_ms"`
		ContentRatings []string `json:"content_ratings"`
	}{DurationMS: durMS}
	return &e
}

func changed(uri string, durMS int64) soloist.Event {
	return soloist.Event{Type: soloist.EvTrackChanged, Item: track(uri, durMS)}
}

func sync(posMS, atMS int64, speed float64) soloist.Event {
	return soloist.Event{Type: soloist.EvPositionSync, Position: &soloist.Position{PositionMS: posMS, TimestampMS: atMS, Speed: speed}}
}

func newTracker() (*Tracker, *memSink) {
	s := &memSink{}
	t := &Tracker{Sink: s, StationID: func() int64 { return 7 }}
	t.SetActive(true)
	return t, s
}

func TestNaturalEndIsCompleted(t *testing.T) {
	tr, s := newTracker()
	tr.Handle(changed("a", 200_000), 1_000)
	tr.Handle(sync(0, 1_000, 1), 1_000)
	// Next track starts right as the first one ends; its position_sync
	// arrives before track_changed.
	tr.Handle(sync(0, 201_500, 1), 201_500)
	e := tr.Handle(changed("b", 180_000), 201_600)
	if e == nil || e.Outcome != store.OutcomeCompleted || e.PlayedMS < 199_000 {
		t.Fatalf("ended = %+v", e)
	}
	if s.plays[0].StationID != 7 || s.plays[1].Outcome != store.OutcomePlaying {
		t.Errorf("plays = %+v", s.plays)
	}
}

func TestEarlySkipIsSkipped(t *testing.T) {
	tr, _ := newTracker()
	tr.Handle(changed("a", 200_000), 0)
	tr.Handle(sync(0, 0, 1), 0)
	e := tr.Handle(changed("b", 200_000), 40_000)
	if e == nil || e.Outcome != store.OutcomeSkipped || e.PlayedMS != 40_000 {
		t.Fatalf("ended = %+v", e)
	}
}

func TestPauseDoesNotAdvancePosition(t *testing.T) {
	tr, _ := newTracker()
	tr.Handle(changed("a", 200_000), 0)
	tr.Handle(sync(0, 0, 1), 0)
	tr.Handle(sync(30_000, 30_000, 0), 30_000) // paused at 0:30
	e := tr.Handle(changed("b", 200_000), 600_000)
	if e.PlayedMS != 30_000 || e.Outcome != store.OutcomeSkipped {
		t.Fatalf("ended = %+v", e)
	}
}

func TestSeekBackKeepsFurthestPosition(t *testing.T) {
	tr, _ := newTracker()
	tr.Handle(changed("a", 200_000), 0)
	tr.Handle(sync(0, 0, 1), 0)
	tr.Handle(sync(10_000, 195_000, 1), 195_000) // seek back near the end
	e := tr.Handle(changed("b", 200_000), 196_000)
	if e.Outcome != store.OutcomeCompleted {
		t.Fatalf("ended = %+v", e)
	}
}

func TestLosingActiveDeviceStopsThePlay(t *testing.T) {
	tr, s := newTracker()
	tr.Handle(changed("a", 200_000), 0)
	tr.Handle(sync(0, 0, 1), 0)
	no := false
	e := tr.Handle(soloist.Event{Type: soloist.EvDeviceChanged, IsActive: &no}, 50_000)
	if e == nil || e.Outcome != store.OutcomeStopped {
		t.Fatalf("ended = %+v", e)
	}
	tr.Handle(changed("b", 200_000), 60_000)
	if len(s.plays) != 1 {
		t.Errorf("recorded a remote play without LogRemote: %+v", s.plays)
	}
}

func TestLogRemoteRecordsOtherDevices(t *testing.T) {
	tr, s := newTracker()
	tr.LogRemote = true
	tr.SetActive(false)
	tr.Handle(changed("a", 200_000), 0)
	if len(s.plays) != 1 {
		t.Errorf("plays = %+v", s.plays)
	}
}

func TestSnapshotOfSameTrackIsNotANewPlay(t *testing.T) {
	tr, s := newTracker()
	tr.Handle(changed("a", 200_000), 0)
	tr.Handle(soloist.Event{Type: soloist.EvPlaybackState, Status: "playing", Item: track("a", 200_000), Position: &soloist.Position{PositionMS: 5_000, TimestampMS: 5_000, Speed: 1}}, 5_000)
	if len(s.plays) != 1 {
		t.Errorf("plays = %+v", s.plays)
	}
	tr.Handle(changed("a", 200_000), 200_500) // repeat-one
	if len(s.plays) != 2 || s.plays[0].Outcome != store.OutcomeCompleted {
		t.Errorf("repeat should close the first play as completed: %+v", s.plays)
	}
}

func TestOutcomeThresholds(t *testing.T) {
	cases := []struct {
		played, dur int64
		want        string
	}{
		{190_000, 200_000, store.OutcomeCompleted},
		{179_000, 200_000, store.OutcomeSkipped},
		{181_000, 200_000, store.OutcomeCompleted}, // past 90%
		{54_000, 60_000, store.OutcomeCompleted},   // 90% of a short track
		{30_000, 0, store.OutcomeSkipped},
		{60_000, 0, store.OutcomeCompleted},
	}
	for _, c := range cases {
		if got := Outcome(c.played, c.dur); got != c.want {
			t.Errorf("Outcome(%d, %d) = %s, want %s", c.played, c.dur, got, c.want)
		}
	}
}
