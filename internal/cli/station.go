package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/michaelyang12/tonearm/internal/soloist"
	"github.com/michaelyang12/tonearm/internal/station"
	"github.com/michaelyang12/tonearm/internal/store"
)

func (a *app) stationCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "station",
		Short: "Start, stop and inspect radio stations that refill themselves",
		Long: `A station is a JSON spec: a name, a brief, seed tracks and rules. tonearm
plays the seeds; when fewer than 3 queued tracks remain, the daemon asks a
headless claude -p (read-only spindle access) for 8 more and queues them.

A station stops by itself when its budget or the daily budget is spent,
after its time limit (default 4 hours), when playback moves to another
device, after 15 minutes paused, after 5 skips in a row, or after 3 failed
refills. tonearm station stop (or tonearm stop) ends it at once.`,
	}
	cmd.AddCommand(a.stationStartCmd(), a.stationStopCmd(), a.stationShowCmd(), a.stationLsCmd(), a.stationPreviewCmd())
	return cmd
}

func (a *app) stationStartCmd() *cobra.Command {
	var hours, budget float64
	var queueOnly bool
	cmd := &cobra.Command{
		Use:   "start <spec.json | ->",
		Short: "Start a station from a spec file (- reads stdin); replaces the active one",
		Example: `  tonearm station start ~/.local/share/tonearm/stations/late-night.json
  tonearm station start - --hours 2 --budget 1 < spec.json`,
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			data, err := readSpec(a.stdin, args[0])
			if err != nil {
				return err
			}
			spec, err := station.Parse(data)
			if err != nil {
				return &cliError{err: err, fix: "tonearm station start --help", code: exitUsage}
			}
			cfg, err := a.config()
			if err != nil {
				return err
			}
			if hours == 0 {
				hours = cfg.Hours()
			}
			if budget == 0 {
				budget = cfg.StationBudget()
			}
			if hours < 0 || budget < 0 {
				return usageError(c, errors.New("--hours and --budget must be positive"))
			}
			ctx := c.Context()
			seeds, err := a.argsToURIs(ctx, spec.SeedTracks)
			if err != nil {
				return err
			}
			for _, u := range seeds {
				if uriKind(u) != "track" {
					return usageError(c, fmt.Errorf("seed_tracks must be tracks, got %s", u))
				}
			}
			spec.SeedTracks = seeds
			// Check the daemon is up and logged in before recording anything.
			cl, err := a.connect(ctx, true)
			if err != nil {
				return err
			}
			cl.Close()
			db, err := a.openDB()
			if err != nil {
				return err
			}
			st, err := db.StartStation(spec.Name, spec.JSON(), a.now().Add(time.Duration(hours*float64(time.Hour))), budget)
			if err != nil {
				return err
			}
			var cmds []soloist.Command
			queue := seeds
			if !queueOnly {
				cmds = append(cmds, soloist.Cmd("play", "uri", seeds[0]))
				queue = seeds[1:]
			}
			for _, u := range queue {
				cmds = append(cmds, soloist.Cmd("add_to_queue", "uri", u))
			}
			if err := a.control(ctx, !queueOnly, cmds...); err != nil {
				db.StopStation(st.ID, "could not start playback: "+err.Error())
				return err
			}
			if err := db.RecordQueued(store.URIsOnly(queue), "seed", st.ID); err != nil {
				return err
			}
			if a.jsonOut {
				return a.writeJSON(stationJSON(st, spec, 0))
			}
			fmt.Fprintf(a.stdout, "station %d %q started: %d seed tracks; stops after %s or $%.2f of refills\n",
				st.ID, st.Name, len(seeds), formatHours(hours), budget)
			return nil
		},
	}
	cmd.Flags().Float64Var(&hours, "hours", 0, "stop after this many hours (default: station_hours, 4)")
	cmd.Flags().Float64Var(&budget, "budget", 0, "stop after refills cost this much, in USD (default: station_budget_usd, 2.00)")
	cmd.Flags().BoolVar(&queueOnly, "queue", false, "queue the seeds after what is playing instead of starting now")
	return cmd
}

func readSpec(stdin io.Reader, arg string) ([]byte, error) {
	if arg == "-" {
		return io.ReadAll(stdin)
	}
	data, err := os.ReadFile(arg)
	if err != nil {
		return nil, &cliError{err: err, code: exitNotFound}
	}
	return data, nil
}

func (a *app) stopStation(reason string) (store.Station, bool, error) {
	db, err := a.openDB()
	if err != nil {
		return store.Station{}, false, err
	}
	st, err := db.ActiveStation()
	if errors.Is(err, store.ErrNoStation) {
		return st, false, nil
	}
	if err != nil {
		return st, false, err
	}
	ok, err := db.StopStation(st.ID, reason)
	return st, ok, err
}

func (a *app) stationStopCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Stop the active station's refills (the music already queued plays on; tonearm stop also pauses)",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			st, stopped, err := a.stopStation("stopped by the user")
			if err != nil {
				return err
			}
			return a.reportStop(st, stopped)
		},
	}
}

func (a *app) reportStop(st store.Station, stopped bool) error {
	if a.jsonOut {
		out := map[string]any{"stopped": stopped}
		if stopped {
			out["station"] = st.ID
		}
		return a.writeJSON(out)
	}
	if stopped {
		fmt.Fprintf(a.stdout, "station %d %q stopped\n", st.ID, st.Name)
	} else {
		fmt.Fprintln(a.stdout, "no station was playing")
	}
	return nil
}

// stopCmd is the one command to make everything stop: the station and the
// music.
func (a *app) stopCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Stop the active station and pause playback",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			st, stopped, err := a.stopStation("stopped by the user")
			if err != nil {
				return err
			}
			if err := a.control(c.Context(), false, soloist.Cmd("pause")); err != nil && !errors.Is(err, soloist.ErrNotRunning) {
				return err
			}
			return a.reportStop(st, stopped)
		},
	}
}

type stationOut struct {
	store.Station
	Brief      string          `json:"brief"`
	SeedTracks []string        `json:"seed_tracks"`
	Rules      station.Rules   `json:"rules"`
	SpentUSD   float64         `json:"spent_usd"`
	Plays      *stationPlays   `json:"plays,omitempty"`
	Refills    []store.Refill  `json:"refills,omitempty"`
	Pending    []string        `json:"pending,omitempty"`
	Active     bool            `json:"active"`
	Recent     []historyRowOut `json:"recent,omitempty"`
}

type stationPlays struct {
	Total     int `json:"total"`
	Completed int `json:"completed"`
	Skipped   int `json:"skipped"`
}

func stationJSON(st store.Station, spec station.Spec, spent float64) stationOut {
	return stationOut{Station: st, Brief: spec.Brief, SeedTracks: spec.SeedTracks, Rules: spec.Rules, SpentUSD: spent, Active: st.Active()}
}

func (a *app) stationShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show [<station id>]",
		Short: "Show the active station (or one by ID): brief, spend, plays, refills, what is queued",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			db, err := a.openDB()
			if err != nil {
				return err
			}
			var st store.Station
			if len(args) == 1 {
				id, perr := strconv.ParseInt(args[0], 10, 64)
				if perr != nil {
					return usageError(c, fmt.Errorf("station id must be a number, got %q", args[0]))
				}
				st, err = db.Station(id)
			} else {
				st, err = db.ActiveStation()
			}
			if errors.Is(err, store.ErrNoStation) {
				return withFix(err, "tonearm station ls", "", exitNotFound)
			}
			if err != nil {
				return err
			}
			spec, _ := station.Parse([]byte(st.Spec))
			spent, err := db.StationSpend(st.ID)
			if err != nil {
				return err
			}
			out := stationJSON(st, spec, spent)
			plays, total, err := db.History(store.HistoryQuery{StationID: st.ID})
			if err != nil {
				return err
			}
			out.Plays = &stationPlays{Total: total}
			for _, p := range plays {
				switch p.Outcome {
				case store.OutcomeCompleted:
					out.Plays.Completed++
				case store.OutcomeSkipped:
					out.Plays.Skipped++
				}
			}
			for _, p := range plays[:min(len(plays), 10)] {
				out.Recent = append(out.Recent, historyRow(p))
			}
			if out.Refills, err = db.Refills(st.ID); err != nil {
				return err
			}
			pending, err := db.PendingQueued(st.ID)
			if err != nil {
				return err
			}
			for _, q := range pending {
				out.Pending = append(out.Pending, q.URI)
			}
			if a.jsonOut {
				return a.writeJSON(out)
			}
			state := "playing"
			if !st.Active() {
				state = "stopped " + a.ago(st.StoppedAt) + ": " + st.StopReason
			}
			failed := 0
			for _, r := range out.Refills {
				if r.Error != "" {
					failed++
				}
			}
			a.printFields(
				"station", fmt.Sprintf("%d %s", st.ID, st.Name),
				"state", state,
				"brief", spec.Brief,
				"started", a.ago(st.StartedAt),
				"ends", time.UnixMilli(st.EndsAt).Local().Format("15:04"),
				"spent", fmt.Sprintf("$%.2f of $%.2f", spent, st.BudgetUSD),
				"refills", fmt.Sprintf("%d (%d failed)", len(out.Refills), failed),
				"plays", fmt.Sprintf("%d (%d completed, %d skipped)", total, out.Plays.Completed, out.Plays.Skipped),
				"queued next", strconv.Itoa(len(out.Pending)),
			)
			if len(out.Recent) > 0 {
				fmt.Fprintln(a.stdout)
				a.printHistory(out.Recent)
			}
			return nil
		},
	}
}

func (a *app) stationLsCmd() *cobra.Command {
	var limit int
	cmd := &cobra.Command{
		Use:   "ls",
		Short: "List stations, newest first",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			db, err := a.openDB()
			if err != nil {
				return err
			}
			sts, total, err := db.Stations(limit)
			if err != nil {
				return err
			}
			items := make([]stationOut, 0, len(sts))
			rows := make([][]string, 0, len(sts))
			for _, st := range sts {
				spec, _ := station.Parse([]byte(st.Spec))
				spent, err := db.StationSpend(st.ID)
				if err != nil {
					return err
				}
				items = append(items, stationJSON(st, spec, spent))
				state := "playing"
				if !st.Active() {
					state = st.StopReason
				}
				rows = append(rows, []string{strconv.FormatInt(st.ID, 10), st.Name, a.ago(st.StartedAt), fmt.Sprintf("$%.2f", spent), state})
			}
			if a.jsonOut {
				return a.writeJSON(newList(items, total, "pass --limit 0 for all"))
			}
			a.printTable([]string{"ID", "NAME", "STARTED", "SPENT", "STATE"}, rows)
			return nil
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 20, "how many stations (0 for all)")
	return cmd
}

func formatHours(h float64) string {
	if h == float64(int(h)) {
		return fmt.Sprintf("%d hours", int(h))
	}
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", h), "0"), ".") + " hours"
}

// ago formats a unix-ms time relative to now.
func (a *app) ago(ms int64) string {
	if ms == 0 {
		return ""
	}
	d := a.now().Sub(time.UnixMilli(ms))
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh%02dm ago", int(d.Hours()), int(d.Minutes())%60)
	}
	return time.UnixMilli(ms).Local().Format(time.DateOnly)
}

// stationPreviewCmd runs one refill for a spec and prints the picks without
// queueing anything, to try a brief before starting a station.
func (a *app) stationPreviewCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "preview <spec.json | ->",
		Short: "Run one refill for a spec and print the picks and cost, without playing or queueing",
		Args:  cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			data, err := readSpec(a.stdin, args[0])
			if err != nil {
				return err
			}
			spec, err := station.Parse(data)
			if err != nil {
				return &cliError{err: err, fix: "tonearm station preview --help", code: exitUsage}
			}
			cfg, err := a.config()
			if err != nil {
				return err
			}
			bin, err := station.LocateClaude(cfg.ClaudePath)
			if err != nil {
				return err
			}
			r := station.Runner{Claude: bin, Model: cfg.Model(), BudgetUSD: cfg.RefillBudget(), Dir: a.paths.DataDir + "/refill", Env: os.Environ()}
			res, err := r.Run(c.Context(), station.Prompt(spec, station.History{}, station.RefillSize, a.docs.TrackLookup))
			if err != nil {
				return withFix(fmt.Errorf("refill preview failed ($%.2f spent): %w", res.CostUSD, err), "", "", exitError)
			}
			kept, dropped := station.Filter(res.Picks, map[string]bool{}, nil, spec.Rules)
			if a.jsonOut {
				return a.writeJSON(map[string]any{"picks": kept, "dropped": orEmpty(dropped), "cost_usd": res.CostUSD, "model": cfg.Model()})
			}
			rows := make([][]string, 0, len(kept))
			for _, p := range kept {
				rows = append(rows, []string{p.Artist, p.Title, p.Reason, p.URI})
			}
			a.printTable([]string{"ARTIST", "TITLE", "WHY", "URI"}, rows)
			for _, d := range dropped {
				fmt.Fprintln(a.stdout, "dropped: "+d)
			}
			fmt.Fprintf(a.stdout, "cost $%.3f with %s\n", res.CostUSD, cfg.Model())
			return nil
		},
	}
}
