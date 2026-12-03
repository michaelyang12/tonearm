package station

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/michaelyang12/tonearm/internal/store"
)

// RefillSize is how many tracks one refill asks for.
const RefillSize = 8

// History is what a refill prompt says about the station so far.
type History struct {
	Plays   []store.Play // this station's plays, oldest first
	Pending []string     // queued, not yet played, in order
	Used    int          // every URI the station has queued or played
}

// Prompt is the instruction for one refill. The model reads the user's
// taste through spindle, picks new music from its own knowledge and the
// web, finds URIs as lookup (AGENTS.md's "Finding a track") says, and
// answers in RefillSchema.
func Prompt(s Spec, h History, n int, lookup string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are picking the next %d tracks for a radio station that is playing right now on the user's speaker.\n\n", n)
	fmt.Fprintf(&b, "Station: %s\nBrief: %s\n", s.Name, s.Brief)
	fmt.Fprintf(&b, "Rules:\n- At least %d other artists between two tracks by the same artist.\n", s.Rules.Gap())
	fmt.Fprintf(&b, "- About %d%% of the picks should be music the user does not have in their library; the rest from their library.\n", int(s.Rules.New()*100+0.5))
	if len(s.Rules.AvoidArtists) > 0 {
		fmt.Fprintf(&b, "- Never pick these artists: %s.\n", strings.Join(s.Rules.AvoidArtists, ", "))
	}
	if s.Rules.Notes != "" {
		fmt.Fprintf(&b, "- %s\n", s.Rules.Notes)
	}
	b.WriteString("\nPlayed on this station so far, oldest first (completed = listened through, skipped = skipped early):\n")
	if len(h.Plays) == 0 {
		b.WriteString("- nothing yet\n")
	}
	for _, p := range h.Plays {
		fmt.Fprintf(&b, "- %s - %s (%s)\n", p.Artist, p.Name, p.Outcome)
	}
	b.WriteString("\nAlready queued, playing next (do not pick these again):\n")
	if len(h.Pending) == 0 {
		b.WriteString("- nothing\n")
	}
	for _, u := range h.Pending {
		fmt.Fprintf(&b, "- %s\n", u)
	}
	fmt.Fprintf(&b, "\nThe station has used %d tracks; tonearm drops any repeat, so pick tracks not listed above.\n", h.Used)
	b.WriteString(`
Continue the station naturally from where it is now. Lean toward what the user listened through and away from artists they skipped.

Ground your picks in the user's taste with the spindle CLI (read-only; flags go after the command name):
- spindle profile
- spindle top tracks --range short --json   (also medium, long)
- spindle find <words> --type track --json
- spindle tag ls <tag> --type track --json
- spindle sql "<read-only SELECT>" --json   (spindle schema lists tables)

Pick the new music from your own knowledge of what fits the brief and their taste. Search the web when you are unsure a song exists, fits, or is by that artist, or to find something recent; keep searches few, since every one costs.

Find each track's URI this way:

`)
	b.WriteString(lookup)
	b.WriteString(`

Use only spindle commands, web search and web fetch. Do not explain; answer only with the JSON.

Answer with tracks in play order: uri (spotify:track:...), artist, title, and a short reason.
`)
	return b.String()
}

// RefillSchema is the JSON Schema refills answer in.
const RefillSchema = `{"type":"object","additionalProperties":false,"required":["tracks"],"properties":{"tracks":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["uri","artist","title"],"properties":{"uri":{"type":"string"},"artist":{"type":"string"},"title":{"type":"string"},"reason":{"type":"string"}}}}}}`

// Pick is one track a refill proposed.
type Pick struct {
	URI    string `json:"uri"`
	Artist string `json:"artist"`
	Title  string `json:"title"`
	Reason string `json:"reason,omitempty"`
}

var trackURI = regexp.MustCompile(`^spotify:track:[0-9A-Za-z]{22}$`)

// Filter keeps picks that are track URIs, new to the station, not by an
// avoided artist, and far enough from the same artist. recent lists the
// artists most recently played or queued, newest last. It returns the kept
// picks and why each other one was dropped.
func Filter(picks []Pick, used map[string]bool, recent []string, r Rules) (kept []Pick, dropped []string) {
	avoid := map[string]bool{}
	for _, a := range r.AvoidArtists {
		avoid[fold(a)] = true
	}
	seen := map[string]bool{}
	window := append([]string(nil), recent...)
	gap := r.Gap()
	for _, p := range picks {
		p.URI = strings.TrimSpace(p.URI)
		reason := ""
		switch {
		case !trackURI.MatchString(p.URI):
			reason = "not a track URI"
		case used[p.URI] || seen[p.URI]:
			reason = "already used by this station"
		case avoid[fold(p.Artist)]:
			reason = "artist is on the avoid list"
		case gap > 0 && within(window, fold(p.Artist), gap):
			reason = fmt.Sprintf("same artist within %d tracks", gap)
		}
		if reason != "" {
			dropped = append(dropped, fmt.Sprintf("%s - %s (%s): %s", p.Artist, p.Title, p.URI, reason))
			continue
		}
		seen[p.URI] = true
		kept = append(kept, p)
		window = append(window, p.Artist)
	}
	return kept, dropped
}

// within reports whether artist appears among the last n entries.
func within(window []string, artist string, n int) bool {
	if artist == "" {
		return false
	}
	for i := len(window) - 1; i >= 0 && i >= len(window)-n; i-- {
		if fold(window[i]) == artist {
			return true
		}
	}
	return false
}

func fold(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
