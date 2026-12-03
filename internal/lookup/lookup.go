// Package lookup asks a headless Claude for the one track someone meant when
// what they typed after `tonearm play` matched nothing in their library. The
// run is a station refill run with a different prompt: the same sandbox,
// tools and answer schema, asked for one track instead of eight.
package lookup

import (
	"fmt"
	"regexp"

	"github.com/michaelyang12/tonearm/internal/station"
)

var trackURI = regexp.MustCompile(`^spotify:track:[0-9A-Za-z]{22}$`)

// Prompt asks for the track query means. guide is AGENTS.md's "Finding a
// track" section.
func Prompt(query, guide string) string {
	return fmt.Sprintf(`Someone ran tonearm play with this text, meaning one song:

%q

Their Spotify library has no match for it (spindle find found nothing), so the song is probably outside the library, or the text is misspelled, abbreviated or in an odd order.

Work out the song: its artist and title. The text may put the artist first or last, leave the artist out, misspell names or carry extra words. If it names only an artist, or could be several songs and nothing points to one, answer with no tracks.

Find its URI this way:

%s

Use only spindle commands, web search and web fetch. Answer with exactly one track (uri as spotify:track:<id>, artist, title, and a short reason saying how you found it), or with no tracks if you could not find the song with confidence. Do not explain outside the JSON.
`, query, guide)
}

// Choose returns the track a lookup answered with; ok is false when it
// found none or answered with something that is not a track URI.
func Choose(picks []station.Pick) (station.Pick, bool) {
	if len(picks) == 0 || !trackURI.MatchString(picks[0].URI) {
		return station.Pick{}, false
	}
	return picks[0], true
}
