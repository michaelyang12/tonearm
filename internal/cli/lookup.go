package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/michaelyang12/tonearm/internal/lookup"
	"github.com/michaelyang12/tonearm/internal/station"
)

// lookupTimeout bounds one web lookup; someone is waiting at the terminal.
const lookupTimeout = 2 * time.Minute

// lookupTrack asks a headless Claude for the track query means, when the
// library had none: it searches the web, checks the ID, and falls back to
// spindle resolve, as AGENTS.md's "Finding a track" says. It costs at most
// refill_budget_usd and uses refill_model.
func (a *app) lookupTrack(ctx context.Context, query string) (string, error) {
	cfg, err := a.config()
	if err != nil {
		return "", err
	}
	bin, err := station.LocateClaude(cfg.ClaudePath)
	if errors.Is(err, station.ErrNoClaude) {
		return "", withFix(fmt.Errorf("no track in your library matches %q, and claude is not installed to look further", query),
			"tonearm play spotify:track:<id>", "pass a Spotify URI or link instead", exitNotFound)
	}
	if err != nil {
		return "", err
	}
	if !a.jsonOut {
		fmt.Fprintf(a.stderr, "%q is not in your library; asking Claude to find it (up to $%.2f)...\n", query, cfg.RefillBudget())
	}
	r := station.Runner{
		Claude:    bin,
		Model:     cfg.Model(),
		BudgetUSD: cfg.RefillBudget(),
		Dir:       filepath.Join(a.paths.DataDir, "lookup"),
		Env:       os.Environ(),
		Timeout:   lookupTimeout,
	}
	res, err := r.Run(ctx, lookup.Prompt(query, a.docs.TrackLookup))
	if err != nil {
		return "", withFix(fmt.Errorf("looking up %q failed ($%.2f spent): %w", query, res.CostUSD, err),
			"tonearm play spotify:track:<id>", "pass a Spotify URI or link instead", exitError)
	}
	pick, ok := lookup.Choose(res.Picks)
	if !ok {
		return "", withFix(fmt.Errorf("could not find %q in your library or on the web ($%.2f spent)", query, res.CostUSD),
			"tonearm play spotify:track:<id>", "check the spelling, add the artist's name, or pass a URI", exitNotFound)
	}
	if !a.jsonOut {
		fmt.Fprintf(a.stderr, "found %s by %s (%s; $%.2f): %s\n", pick.Title, pick.Artist, pick.URI, res.CostUSD, pick.Reason)
	}
	return pick.URI, nil
}
