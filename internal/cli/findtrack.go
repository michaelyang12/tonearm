package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/michaelyang12/tonearm/internal/spindle"
)

// trackRow is one track `spindle find --type track --json` returned.
type trackRow struct {
	URI     string `json:"uri"`
	Name    string `json:"name"`
	Artists []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"artists"`
	// Exact is spindle's verdict that the row's title, or artist and title,
	// is what was asked for. tonearm never compares names itself.
	Exact bool `json:"exact"`
}

func (r trackRow) artist() string {
	names := make([]string, len(r.Artists))
	for i, a := range r.Artists {
		names[i] = a.Name
	}
	return strings.Join(names, ", ")
}

func (r trackRow) artistIDs() []string {
	ids := make([]string, len(r.Artists))
	for i, a := range r.Artists {
		ids[i] = a.ID
	}
	return ids
}

type trackFindResult struct {
	Items []trackRow `json:"items"`
	Total int        `json:"total"`
}

// findLibraryTrack hands what was typed, unchanged, to spindle find, which
// is local and spends no Spotify quota. found is false when nothing in the
// library matches; several matches with no single exact song are an error
// listing them, rather than a guess.
func (a *app) findLibraryTrack(ctx context.Context, query string) (uri string, found bool, err error) {
	sp, err := a.spindle()
	if err != nil {
		return "", false, err
	}
	var res trackFindResult
	if err := sp.JSON(ctx, &res, "find", query, "--type", "track"); err != nil {
		var se *spindle.Error
		if errors.As(err, &se) && se.ExitCode == exitNotFound {
			return "", false, nil
		}
		return "", false, err
	}
	if len(res.Items) == 0 {
		return "", false, nil
	}
	if row, ok := pickLibraryTrack(res); ok {
		return row.URI, true, nil
	}
	return "", false, ambiguousTrack(query, res)
}

// pickLibraryTrack takes the only match, or the one song spindle marked
// exact (a song saved more than once is still one song: same title, same
// artists). find ranks by how much the user likes each track, so the first
// copy is their favorite.
func pickLibraryTrack(res trackFindResult) (trackRow, bool) {
	if len(res.Items) == 1 && res.Total <= 1 {
		return res.Items[0], true
	}
	var exact []trackRow
	for _, r := range res.Items {
		if r.Exact {
			exact = append(exact, r)
		}
	}
	if len(exact) == 0 {
		return trackRow{}, false
	}
	for _, r := range exact[1:] {
		if r.Name != exact[0].Name || !slices.Equal(r.artistIDs(), exact[0].artistIDs()) {
			return trackRow{}, false
		}
	}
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
		"tonearm play <one of the URIs>", "add words from the title or the artist's name, or pass the URI", exitNotFound)
}
