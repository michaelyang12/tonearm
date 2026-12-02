package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/michaelyang12/tonearm/internal/fakesoloist"
)

func trackURI(c string) string { return "spotify:track:" + strings.Repeat(c, 22) }

func TestPlayPlaysFirstAndQueuesRest(t *testing.T) {
	e := newCLI(t)
	s := fakesoloist.Start(t, e.paths.SoloistDataDir())
	s.SetActive(false)
	e.ok("play", trackURI("a"), "https://open.spotify.com/track/"+strings.Repeat("b", 22)+"?si=x")
	want := []string{"activate", "play " + trackURI("a"), "add_to_queue " + trackURI("b")}
	if got := s.Commands(); !reflect.DeepEqual(got, want) {
		t.Errorf("commands = %v, want %v", got, want)
	}
}

func TestPlayResolvesNamesThroughSpindle(t *testing.T) {
	e := newCLI(t)
	s := fakesoloist.Start(t, e.paths.SoloistDataDir())
	e.script("spindle", `echo '{"items":[{"query":"Bonobo - Kerala","best":{"uri":"`+trackURI("k")+`","name":"Kerala","artists":["Bonobo"],"quality":"exact"}}],"remaining":[]}'`)
	e.ok("play", "Bonobo - Kerala")
	if got := s.Commands(); len(got) != 1 || got[0] != "play "+trackURI("k") {
		t.Errorf("commands = %v", got)
	}
}

func TestPlayRefusesWeakMatches(t *testing.T) {
	e := newCLI(t)
	fakesoloist.Start(t, e.paths.SoloistDataDir())
	e.script("spindle", `echo '{"items":[{"query":"X - Y","best":{"uri":"`+trackURI("w")+`","name":"Z","artists":["Q"],"quality":"weak"}}],"remaining":[]}'`)
	ej := e.fail(exitNotFound, "play", "X - Y")
	if !strings.Contains(ej.Error, "weak match") {
		t.Errorf("got %+v", ej)
	}
}

func TestPlayPlaylistByName(t *testing.T) {
	e := newCLI(t)
	s := fakesoloist.Start(t, e.paths.SoloistDataDir())
	e.script("spindle", `echo '{"items":[{"type":"playlist","uri":"spotify:playlist:p1","name":"Sunday Slow"},{"type":"playlist","uri":"spotify:playlist:p2","name":"Sunday Slow II"}]}'`)
	e.ok("play", "--playlist", "sunday slow", "--shuffle")
	want := []string{"set_shuffle", "play spotify:playlist:p1"}
	if got := s.Commands(); !reflect.DeepEqual(got, want) {
		t.Errorf("commands = %v, want %v", got, want)
	}
	e.script("spindle", `echo '{"items":[{"type":"playlist","uri":"spotify:playlist:p1","name":"Chill A"},{"type":"playlist","uri":"spotify:playlist:p2","name":"Chill B"}]}'`)
	ej := e.fail(exitNotFound, "play", "--playlist", "chill")
	if !strings.Contains(ej.Error, "more than one") {
		t.Errorf("ambiguous: %+v", ej)
	}
}

func TestPlayRefusesQueueingNonTracks(t *testing.T) {
	e := newCLI(t)
	fakesoloist.Start(t, e.paths.SoloistDataDir())
	e.fail(exitUsage, "play", trackURI("a"), "spotify:album:"+strings.Repeat("c", 22))
}

func TestControlNeedsLogin(t *testing.T) {
	e := newCLI(t)
	s := fakesoloist.Start(t, e.paths.SoloistDataDir())
	s.SetLoggedIn(false)
	ej := e.fail(exitAuth, "pause")
	if !strings.Contains(ej.Note, "pick the device") {
		t.Errorf("got %+v", ej)
	}
}

func TestControlWithoutDaemon(t *testing.T) {
	e := newCLI(t)
	ej := e.fail(exitNotFound, "skip")
	if ej.Fix != "tonearm daemon" {
		t.Errorf("got %+v", ej)
	}
}

func TestNowAndQueue(t *testing.T) {
	e := newCLI(t)
	fakesoloist.Start(t, e.paths.SoloistDataDir())
	var n nowJSON
	e.jsonOK(&n, "now")
	if n.Track == nil || n.Track.Name != "Now Song" || n.Track.Artist != "Now Artist" || n.PositionMS != 1000 {
		t.Errorf("now = %+v", n)
	}
	e.ok("queue", "add", trackURI("q"))
	var l List[trackJSON]
	e.jsonOK(&l, "queue", "ls")
	if len(l.Items) != 1 || l.Items[0].URI != trackURI("q") || l.Items[0].Source != "queue" {
		t.Errorf("queue = %+v", l)
	}
}

func TestVolumeValidates(t *testing.T) {
	e := newCLI(t)
	s := fakesoloist.Start(t, e.paths.SoloistDataDir())
	e.fail(exitUsage, "volume", "120")
	e.ok("volume", "40%")
	if got := s.Commands(); len(got) != 1 || got[0] != "set_volume" {
		t.Errorf("commands = %v", got)
	}
}

func writeSpec(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "spec.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}
