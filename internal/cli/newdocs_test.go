package cli

import (
	"os"
	"strings"
	"testing"
)

// The refill prompt carries AGENTS.md's "Finding a track" section; renaming
// or emptying it would silently leave refills with no lookup guide.
func TestNewDocsCutsTrackLookupFromAgentsMD(t *testing.T) {
	data, err := os.ReadFile("../../AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	d := NewDocs(string(data), "skill")
	for _, want := range []string{"spindle find", "oembed", "spindle resolve", "spotify:track:<id>"} {
		if !strings.Contains(d.TrackLookup, want) {
			t.Errorf("TrackLookup lacks %q:\n%s", want, d.TrackLookup)
		}
	}
	if strings.Contains(d.TrackLookup, "## ") {
		t.Errorf("TrackLookup runs into the next section:\n%s", d.TrackLookup)
	}
	if strings.Contains(d.Agents, contributingHeading) {
		t.Error("Agents still has the contributing section")
	}
	if !strings.Contains(d.Agents, trackLookupHeading) {
		t.Error("Agents lost the Finding a track section")
	}
}

func TestSectionMissingHeading(t *testing.T) {
	if got := section("# Doc\n\n## Other\nbody\n", "## Finding a track"); got != "" {
		t.Errorf("section = %q, want empty", got)
	}
}
