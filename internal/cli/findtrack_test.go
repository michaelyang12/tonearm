package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/michaelyang12/tonearm/internal/fakesoloist"
)

// fakeSpindle answers find with find; any other spindle command fails.
// Every call must end in --json: tonearm never reads spindle's tables.
// The arguments of the last call are saved to e.bin/spindle.args.
func (e *cliEnv) fakeSpindle(find string) {
	e.t.Helper()
	e.script("spindle", `printf '%s\n' "$@" > "${0%/*}/spindle.args"
for a; do last=$a; done
[ "$last" = --json ] || { echo "spindle called without --json: $*" >&2; exit 97; }
case "$1" in
find) `+find+` ;;
*) echo "unexpected spindle $1" >&2; exit 98 ;;
esac`)
}

// fakeClaude prints body as claude -p's output; a body of "" makes any
// call fail, for tests where the library must answer.
func (e *cliEnv) fakeClaude(body string) {
	e.t.Helper()
	if body == "" {
		body = `echo "claude must not be called" >&2; exit 99`
	}
	e.script("claude", body)
}

func findJSON(rows ...string) string {
	n := strconv.Itoa(len(rows))
	return `echo '{"items":[` + strings.Join(rows, ",") + `],"total":` + n + `,"shown":` + n + `}'`
}

func row(uri, name, artistID string, exact bool) string {
	return `{"type":"track","uri":"` + uri + `","name":"` + name + `","artists":[{"id":"` + artistID + `","name":"Artist ` + artistID + `"}],"exact":` + strconv.FormatBool(exact) + `}`
}

func lookupAnswer(uri string) string {
	return `echo '{"type":"result","subtype":"success","total_cost_usd":0.04,"structured_output":{"tracks":[{"uri":"` + uri + `","artist":"Monsune","title":"Blissed","reason":"web"}]}}'`
}

func TestPlayPassesTheTextToSpindleUnchanged(t *testing.T) {
	e := newCLI(t)
	s := fakesoloist.Start(t, e.paths.SoloistDataDir())
	e.fakeSpindle(findJSON(row(trackURI("b"), "Blissed", "m", false)))
	e.fakeClaude("")
	e.ok("play", "blissed - monsune")
	args, _ := os.ReadFile(filepath.Join(e.bin, "spindle.args"))
	if got, want := string(args), "find\nblissed - monsune\n--type\ntrack\n--json\n"; got != want {
		t.Errorf("spindle args = %q, want %q", got, want)
	}
	if got := s.Commands(); len(got) != 1 || got[0] != "play "+trackURI("b") {
		t.Errorf("commands = %v", got)
	}
}

func TestPlayTakesTheSongSpindleMarksExact(t *testing.T) {
	e := newCLI(t)
	s := fakesoloist.Start(t, e.paths.SoloistDataDir())
	e.fakeSpindle(findJSON(
		row(trackURI("l"), "Kerala (Live)", "b", false),
		row(trackURI("k"), "Kerala", "b", true),
		row(trackURI("s"), "Kerala", "b", true), // the same song saved twice
	))
	e.fakeClaude("")
	e.ok("play", "Bonobo - Kerala")
	if got := s.Commands(); len(got) != 1 || got[0] != "play "+trackURI("k") {
		t.Errorf("commands = %v", got)
	}
}

func TestPlayListsMatchesWithNoSingleExactSong(t *testing.T) {
	for name, rows := range map[string][]string{
		"none exact":             {row(trackURI("a"), "Home", "a", false), row(trackURI("c"), "Home", "c", false)},
		"two exact songs":        {row(trackURI("a"), "Home", "a", true), row(trackURI("c"), "Home", "c", true)},
		"older spindle, no flag": {`{"type":"track","uri":"` + trackURI("a") + `","name":"Home"}`, `{"type":"track","uri":"` + trackURI("c") + `","name":"Home"}`},
	} {
		t.Run(name, func(t *testing.T) {
			e := newCLI(t)
			fakesoloist.Start(t, e.paths.SoloistDataDir())
			e.fakeSpindle(findJSON(rows...))
			e.fakeClaude("")
			ej := e.fail(exitNotFound, "play", "home")
			if !strings.Contains(ej.Error, trackURI("a")) || !strings.Contains(ej.Error, trackURI("c")) {
				t.Errorf("got %+v", ej)
			}
		})
	}
}

func TestPlayAsksClaudeForSongsOutsideTheLibrary(t *testing.T) {
	e := newCLI(t)
	s := fakesoloist.Start(t, e.paths.SoloistDataDir())
	e.fakeSpindle(findJSON())
	e.fakeClaude(`printf '%s\n' "$@" > "${0%/*}/claude.args"; ` + lookupAnswer(trackURI("w")))
	e.ok("play", "sure monsune")
	if got := s.Commands(); len(got) != 1 || got[0] != "play "+trackURI("w") {
		t.Errorf("commands = %v", got)
	}
	args, _ := os.ReadFile(filepath.Join(e.bin, "claude.args"))
	for _, want := range []string{`"sure monsune"`, "--tools\nBash,WebSearch,WebFetch", "--json-schema"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("claude args lack %q:\n%s", want, args)
		}
	}
}

func TestPlayFailsWhenClaudeFindsNothingUsable(t *testing.T) {
	for name, body := range map[string]string{
		"no tracks": `echo '{"type":"result","subtype":"success","total_cost_usd":0.03,"structured_output":{"tracks":[]}}'`,
		"not a URI": lookupAnswer("spotify:album:nope"),
	} {
		t.Run(name, func(t *testing.T) {
			e := newCLI(t)
			fakesoloist.Start(t, e.paths.SoloistDataDir())
			e.fakeSpindle(findJSON())
			e.fakeClaude(body)
			ej := e.fail(exitNotFound, "play", "zzz nothing")
			if !strings.Contains(ej.Error, "could not find") {
				t.Errorf("got %+v", ej)
			}
		})
	}
}

func TestPlayRefusesAnEmptyName(t *testing.T) {
	e := newCLI(t)
	fakesoloist.Start(t, e.paths.SoloistDataDir())
	e.fakeSpindle(findJSON())
	e.fakeClaude("")
	e.fail(exitUsage, "play", "  ")
}
