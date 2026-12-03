package lookup

import (
	"strings"
	"testing"

	"github.com/michaelyang12/tonearm/internal/station"
)

func TestPromptCarriesQueryAndGuide(t *testing.T) {
	p := Prompt(`blissed "monsune"`, "GUIDE-TEXT")
	for _, want := range []string{`"blissed \"monsune\""`, "GUIDE-TEXT", "no tracks", "exactly one track"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q:\n%s", want, p)
		}
	}
}

func TestChoose(t *testing.T) {
	good := station.Pick{URI: "spotify:track:" + strings.Repeat("a", 22), Artist: "A", Title: "T"}
	if p, ok := Choose([]station.Pick{good}); !ok || p != good {
		t.Errorf("Choose(good) = %+v, %v", p, ok)
	}
	for _, picks := range [][]station.Pick{nil, {{URI: "spotify:album:x"}}, {{URI: "spotify:track:short"}}} {
		if _, ok := Choose(picks); ok {
			t.Errorf("Choose(%+v) accepted", picks)
		}
	}
}
