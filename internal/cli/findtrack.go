package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/michaelyang12/tonearm/internal/spindle"
)

// trackRow is one track `spindle find --type track --json` returned.
type trackRow struct {
	URI     string `json:"uri"`
	Name    string `json:"name"`
	Artists []struct {
		Name string `json:"name"`
	} `json:"artists"`
}

func (r trackRow) artist() string {
	names := make([]string, len(r.Artists))
	for i, a := range r.Artists {
		names[i] = a.Name
	}
	return strings.Join(names, ", ")
}

type trackFindResult struct {
	Items []trackRow `json:"items"`
	Total int        `json:"total"`
}

// queryWords splits what someone typed for a song into search words, in any
// order; a lone "-" (from "artist - title") is not a word.
func queryWords(query string) []string {
	var words []string
	for _, w := range strings.Fields(query) {
		if w != "-" {
			words = append(words, w)
		}
	}
	return words
}

// findLibraryTrack looks a song up in the user's library with spindle find,
// which is local and spends no Spotify quota. found is false when nothing in
// the library matches; several matches with no clear winner are an error
// listing them, rather than a guess.
func (a *app) findLibraryTrack(ctx context.Context, query string) (uri string, found bool, err error) {
	words := queryWords(query)
	if len(words) == 0 {
		return "", false, nil
	}
	sp, err := a.spindle()
	if err != nil {
		return "", false, err
	}
	var res trackFindResult
	args := append(append([]string{"find"}, words...), "--type", "track")
	if err := sp.JSON(ctx, &res, args...); err != nil {
		var se *spindle.Error
		if errors.As(err, &se) && se.ExitCode == exitNotFound {
			return "", false, nil
		}
		return "", false, err
	}
	if row, ok := clearMatch(query, res); ok {
		return row.URI, true, nil
	}
	if len(res.Items) == 0 {
		return "", false, nil
	}
	return "", false, ambiguousTrack(query, res)
}

// clearMatch picks the track a query means: the only match, or the only
// song (one title by one artist, possibly saved more than once) whose title,
// or artist and title in either order, is exactly what was typed.
func clearMatch(query string, res trackFindResult) (trackRow, bool) {
	if len(res.Items) == 1 && res.Total <= 1 {
		return res.Items[0], true
	}
	typed := fold(strings.Join(queryWords(query), " "))
	var exact []trackRow
	for _, r := range res.Items {
		name, artist := fold(r.Name), fold(r.artist())
		if typed == name || typed == artist+" "+name || typed == name+" "+artist {
			exact = append(exact, r)
		}
	}
	if len(exact) == 0 {
		return trackRow{}, false
	}
	for _, r := range exact[1:] {
		if fold(r.Name) != fold(exact[0].Name) || fold(r.artist()) != fold(exact[0].artist()) {
			return trackRow{}, false
		}
	}
	// find ranks by how much the user likes each track: take their favorite
	// copy of the song.
	return exact[0], true
}

func ambiguousTrack(query string, res trackFindResult) error {
	const show = 8
	var names []string
	for i, r := range res.Items {
		if i == show {
			break
		}
		names = append(names, fmt.Sprintf("%s by %s (%s)", r.Name, r.artist(), r.URI))
	}
	more := ""
	if res.Total > len(names) {
		more = fmt.Sprintf("; %d more", res.Total-len(names))
	}
	return withFix(fmt.Errorf("%q matches more than one track in your library: %s%s", query, strings.Join(names, "; "), more),
		"tonearm play <one of the URIs>", "add the artist's name, or pass the URI", exitNotFound)
}

// readAs says how spindle resolve reads a query, so a swapped
// "title - artist" is plain to see.
func readAs(query string) string {
	artist, title, ok := strings.Cut(query, " - ")
	if !ok {
		return ""
	}
	return fmt.Sprintf("read as %q by %q", strings.TrimSpace(title), strings.TrimSpace(artist))
}

func fold(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// readAsAll is readAs for each query, for errors about a whole batch.
func readAsAll(queries []string) string {
	parts := make([]string, 0, len(queries))
	for _, q := range queries {
		if r := readAs(q); r != "" {
			parts = append(parts, fmt.Sprintf("%q %s", q, r))
		}
	}
	return strings.Join(parts, "; ")
}
