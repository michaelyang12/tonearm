package cli

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/michaelyang12/tonearm/internal/fakesoloist"
	"github.com/michaelyang12/tonearm/internal/store"
)

func TestStationStartPlaysSeedsAndRecordsThem(t *testing.T) {
	e := newCLI(t)
	s := fakesoloist.Start(t, e.paths.SoloistDataDir())
	spec := writeSpec(t, `{"name":"Haze","brief":"smoky","seed_tracks":["`+trackURI("a")+`","`+trackURI("b")+`"]}`)
	var out stationOut
	e.jsonOK(&out, "station", "start", spec, "--hours", "2", "--budget", "1.5")
	if out.ID == 0 || out.Name != "Haze" || out.BudgetUSD != 1.5 || !out.Active {
		t.Errorf("station = %+v", out)
	}
	if want := e.now.Add(2 * time.Hour).UnixMilli(); out.EndsAt != want {
		t.Errorf("ends_at = %d, want %d", out.EndsAt, want)
	}
	want := []string{"play " + trackURI("a"), "add_to_queue " + trackURI("b")}
	if got := s.Commands(); !reflect.DeepEqual(got, want) {
		t.Errorf("commands = %v, want %v", got, want)
	}
	var show stationOut
	e.jsonOK(&show, "station", "show")
	if !reflect.DeepEqual(show.Pending, []string{trackURI("b")}) || show.Brief != "smoky" {
		t.Errorf("show = %+v", show)
	}
}

func TestStationStartReplacesActiveStation(t *testing.T) {
	e := newCLI(t)
	fakesoloist.Start(t, e.paths.SoloistDataDir())
	e.ok("station", "start", writeSpec(t, `{"name":"One","brief":"b","seed_tracks":["`+trackURI("a")+`"]}`))
	e.ok("station", "start", writeSpec(t, `{"name":"Two","brief":"b","seed_tracks":["`+trackURI("b")+`"]}`))
	var l List[stationOut]
	e.jsonOK(&l, "station", "ls")
	if len(l.Items) != 2 || l.Items[0].Name != "Two" || !l.Items[0].Active || l.Items[1].StopReason != "replaced by Two" {
		t.Errorf("stations = %+v", l.Items)
	}
}

func TestStationStartRefusesBadSpecAndNoDaemon(t *testing.T) {
	e := newCLI(t)
	ej := e.fail(exitUsage, "station", "start", writeSpec(t, `{"name":"x","seed_tracks":[]}`))
	if !strings.Contains(ej.Error, "brief is required") || !strings.Contains(ej.Error, "seed_tracks") {
		t.Errorf("got %+v", ej)
	}
	e.fail(exitNotFound, "station", "start", writeSpec(t, `{"name":"x","brief":"b","seed_tracks":["`+trackURI("a")+`"]}`))
	var l List[stationOut]
	e.jsonOK(&l, "station", "ls")
	if len(l.Items) != 0 {
		t.Errorf("a station was recorded without a daemon: %+v", l.Items)
	}
}

func TestStopEndsStationAndPauses(t *testing.T) {
	e := newCLI(t)
	s := fakesoloist.Start(t, e.paths.SoloistDataDir())
	e.ok("station", "start", writeSpec(t, `{"name":"One","brief":"b","seed_tracks":["`+trackURI("a")+`"]}`))
	var r map[string]any
	e.jsonOK(&r, "stop")
	if r["stopped"] != true {
		t.Errorf("stop = %v", r)
	}
	if got := s.Commands(); got[len(got)-1] != "pause" {
		t.Errorf("commands = %v", got)
	}
	e.jsonOK(&r, "station", "stop")
	if r["stopped"] != false {
		t.Errorf("second stop = %v", r)
	}
	var show stationOut
	e.jsonOK(&show, "station", "show", "1")
	if show.Active || show.StopReason != "stopped by the user" {
		t.Errorf("show = %+v", show)
	}
	e.fail(exitNotFound, "station", "show")
}

func TestHistoryFilters(t *testing.T) {
	e := newCLI(t)
	db, err := store.Open(e.paths.DBFile())
	if err != nil {
		t.Fatal(err)
	}
	base := e.now.Add(-3 * time.Hour).UnixMilli()
	for i, o := range []string{store.OutcomeCompleted, store.OutcomeSkipped, store.OutcomeCompleted} {
		id, _ := db.StartPlay(store.Play{URI: trackURI(string(rune('a' + i))), Name: "T", Artist: "A", DurationMS: 200_000, StartedAt: base + int64(i)*int64(time.Hour/time.Millisecond)})
		db.EndPlay(id, base+1, 100_000, o)
	}
	db.Close()
	var l List[historyRowOut]
	e.jsonOK(&l, "history")
	if l.Total != 3 || l.Items[0].URI != trackURI("c") {
		t.Errorf("history = %+v", l)
	}
	e.jsonOK(&l, "history", "--skipped")
	if l.Total != 1 || l.Items[0].Outcome != store.OutcomeSkipped {
		t.Errorf("skipped = %+v", l)
	}
	e.jsonOK(&l, "history", "--since", "90m")
	if l.Total != 1 {
		t.Errorf("since 90m = %+v", l)
	}
	e.fail(exitUsage, "history", "--since", "yesterday")
}
