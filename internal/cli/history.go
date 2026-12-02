package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/michaelyang12/tonearm/internal/store"
)

type historyRowOut struct {
	store.Play
	StartedAtISO string `json:"started_at_iso"`
}

func historyRow(p store.Play) historyRowOut {
	return historyRowOut{Play: p, StartedAtISO: time.UnixMilli(p.StartedAt).UTC().Format(time.RFC3339)}
}

func (a *app) historyCmd() *cobra.Command {
	var since, outcome string
	var skipped, completed bool
	var stationID int64
	var limit int
	cmd := &cobra.Command{
		Use:   "history",
		Short: "What tonearm played, newest first, and whether each was completed or skipped",
		Long: `Lists plays newest first. A play is completed when it got within 10s of the
end (or past 90% of the track), skipped when it was cut short, stopped when
playback moved away or ended mid-track, playing while it still runs.`,
		Example: `  tonearm history --since 24h
  tonearm history --skipped --limit 50
  tonearm history --station 3 --json`,
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			q := store.HistoryQuery{StationID: stationID, Limit: limit, Outcome: outcome}
			switch {
			case skipped && completed:
				return usageError(c, fmt.Errorf("pass --skipped or --completed, not both"))
			case skipped:
				q.Outcome = store.OutcomeSkipped
			case completed:
				q.Outcome = store.OutcomeCompleted
			}
			if since != "" {
				t, err := parseSince(since, a.now())
				if err != nil {
					return usageError(c, err)
				}
				q.Since = t
			}
			db, err := a.openDB()
			if err != nil {
				return err
			}
			plays, total, err := db.History(q)
			if err != nil {
				return err
			}
			rows := make([]historyRowOut, len(plays))
			for i, p := range plays {
				rows[i] = historyRow(p)
			}
			if a.jsonOut {
				return a.writeJSON(newList(rows, total, "narrow with --since or --station, or pass --limit 0"))
			}
			a.printHistory(rows)
			if total > len(rows) {
				fmt.Fprintf(a.stdout, "%d of %d shown; narrow with --since, or pass --limit 0\n", len(rows), total)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&since, "since", "", "only plays since a duration ago (90m, 24h, 7d) or a date (2026-12-01)")
	cmd.Flags().BoolVar(&skipped, "skipped", false, "only skipped plays")
	cmd.Flags().BoolVar(&completed, "completed", false, "only completed plays")
	cmd.Flags().StringVar(&outcome, "outcome", "", "only this outcome: completed, skipped, stopped, playing")
	cmd.Flags().Int64Var(&stationID, "station", 0, "only plays of this station ID")
	cmd.Flags().IntVar(&limit, "limit", 20, "how many plays (0 for all)")
	return cmd
}

func (a *app) printHistory(rows []historyRowOut) {
	table := make([][]string, 0, len(rows))
	for _, r := range rows {
		st := ""
		if r.StationID != 0 {
			st = strconv.FormatInt(r.StationID, 10)
		}
		table = append(table, []string{
			time.UnixMilli(r.StartedAt).Local().Format("Jan 02 15:04"),
			r.Outcome,
			clock(r.PlayedMS) + "/" + clock(r.DurationMS),
			r.Artist, r.Name, st,
		})
	}
	a.printTable([]string{"WHEN", "OUTCOME", "PLAYED", "ARTIST", "TITLE", "STATION"}, table)
}

// parseSince reads "90m", "24h", "7d" or a date.
func parseSince(s string, now time.Time) (time.Time, error) {
	if strings.HasSuffix(s, "d") {
		if n, err := strconv.Atoi(strings.TrimSuffix(s, "d")); err == nil && n > 0 {
			return now.AddDate(0, 0, -n), nil
		}
	}
	if d, err := time.ParseDuration(s); err == nil && d > 0 {
		return now.Add(-d), nil
	}
	if t, err := time.ParseInLocation(time.DateOnly, s, time.Local); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("--since takes a duration (90m, 24h, 7d) or a date (2026-12-01), got %q", s)
}
