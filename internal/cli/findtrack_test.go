package cli

import (
	"strconv"
	"strings"
	"testing"

	"github.com/michaelyang12/tonearm/internal/fakesoloist"
)

// fakeSpindle answers find and resolve differently; resolve exits 99 when
// a test says it must not be reached. Any call without a trailing --json
// fails: tonearm must never read spindle's tables.
func (e *cliEnv) fakeSpindle(find, resolve string) {
	e.t.Helper()
	if resolve == "" {
		resolve = `echo "resolve must not be called" >&2; exit 99`
	}
	e.script("spindle", `for a; do last=$a; done
[ "$last" = --json ] || { echo "spindle called without --json: $*" >&2; exit 97; }
case "$1" in
find) `+find+` ;;
resolve) `+resolve+` ;;
*) exit 98 ;;
esac`)
}

func findJSON(rows ...string) string {
	return `echo '{"items":[` + strings.Join(rows, ",") + `],"total":` + strconv.Itoa(len(rows)) + `,"shown":` + strconv.Itoa(len(rows)) + `}'`
}

func row(uri, name, artist string) string {
	return `{"type":"track","uri":"` + uri + `","name":"` + name + `","artists":[{"id":"x","name":"` + artist + `"}]}`
}

func TestPlayFindsLibraryTrackInAnyWordOrder(t *testing.T) {
	e := newCLI(t)
	s := fakesoloist.Start(t, e.paths.SoloistDataDir())
	e.fakeSpindle(findJSON(row(trackURI("b"), "Blissed", "Monsune")), "")
	e.ok("play", "blissed - monsune")
	if got := s.Commands(); len(got) != 1 || got[0] != "play "+trackURI("b") {
		t.Errorf("commands = %v", got)
	}
}

func TestPlayTakesTheExactSongAmongSeveral(t *testing.T) {
	e := newCLI(t)
	s := fakesoloist.Start(t, e.paths.SoloistDataDir())
	e.fakeSpindle(findJSON(
		row(trackURI("l"), "Kerala (Live)", "Bonobo"),
		row(trackURI("k"), "Kerala", "Bonobo"),
		row(trackURI("s"), "Kerala", "Bonobo"), // the same song saved twice
	), "")
	e.ok("play", "Bonobo - Kerala")
	if got := s.Commands(); len(got) != 1 || got[0] != "play "+trackURI("k") {
		t.Errorf("commands = %v", got)
	}
}

func TestPlayListsAmbiguousLibraryMatches(t *testing.T) {
	e := newCLI(t)
	fakesoloist.Start(t, e.paths.SoloistDataDir())
	e.fakeSpindle(findJSON(row(trackURI("a"), "Home", "Artist A"), row(trackURI("c"), "Home", "Artist C")), "")
	ej := e.fail(exitNotFound, "play", "home")
	for _, want := range []string{"Home by Artist A", "Home by Artist C", trackURI("a")} {
		if !strings.Contains(ej.Error, want) {
			t.Errorf("error lacks %q: %+v", want, ej)
		}
	}
}

func TestPlayResolvesSongsOutsideTheLibrary(t *testing.T) {
	e := newCLI(t)
	s := fakesoloist.Start(t, e.paths.SoloistDataDir())
	e.fakeSpindle(findJSON(),
		`echo '{"items":[{"query":"Bonobo - Kerala","best":{"uri":"`+trackURI("k")+`","name":"Kerala","artists":"Bonobo","quality":"exact"}}],"remaining":[]}'`)
	e.ok("play", "Bonobo - Kerala")
	if got := s.Commands(); len(got) != 1 || got[0] != "play "+trackURI("k") {
		t.Errorf("commands = %v", got)
	}
}

func TestPlayNameOutsideLibraryNeedsArtistTitle(t *testing.T) {
	e := newCLI(t)
	fakesoloist.Start(t, e.paths.SoloistDataDir())
	e.fakeSpindle(findJSON(), "")
	ej := e.fail(exitNotFound, "play", "some song")
	if !strings.Contains(ej.Note, `"artist - title"`) {
		t.Errorf("got %+v", ej)
	}
}

func TestPlayResolveErrorSaysHowTheNameWasRead(t *testing.T) {
	e := newCLI(t)
	fakesoloist.Start(t, e.paths.SoloistDataDir())
	e.fakeSpindle(findJSON(),
		`echo '{"error":"not calling Spotify until later","fix":"spindle resolve --force","exit_code":75}' >&2; exit 75`)
	ej := e.fail(exitTryLater, "play", "blissed - monsune")
	if !strings.Contains(ej.Error, `read as "monsune" by "blissed"`) {
		t.Errorf("got %+v", ej)
	}
}

func TestClearMatchSingleRowWins(t *testing.T) {
	res := trackFindResult{Items: []trackRow{{URI: "u", Name: "Anything"}}, Total: 1}
	if r, ok := clearMatch("whatever", res); !ok || r.URI != "u" {
		t.Errorf("clearMatch = %+v, %v", r, ok)
	}
}
