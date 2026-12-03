package station

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseSpec(t *testing.T) {
	s, err := Parse([]byte(`{"name":" Late ","brief":"slow","seed_tracks":["spotify:track:x"],"rules":{"artist_gap":2,"new_ratio":0.5}}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "Late" || s.Rules.Gap() != 2 || s.Rules.New() != 0.5 {
		t.Errorf("got %+v", s)
	}
	d, _ := Parse([]byte(`{"name":"a","brief":"b","seed_tracks":["x"]}`))
	if d.Rules.Gap() != 3 || d.Rules.New() != 0.2 {
		t.Errorf("defaults: gap %d new %v", d.Rules.Gap(), d.Rules.New())
	}
	_, err = Parse([]byte(`{"name":"","brief":"","seed_tracks":[],"rules":{"artist_gap":99,"new_ratio":2}}`))
	for _, want := range []string{"name is required", "brief is required", "seed_tracks", "artist_gap", "new_ratio"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q in %v", want, err)
		}
	}
	if _, err := Parse([]byte(`{"name":"a","brief":"b","seed_tracks":["x"],"rules":{"artistgap":1}}`)); err == nil {
		t.Error("an unknown rule must be refused")
	}
}

func TestShouldStop(t *testing.T) {
	start := time.Date(2026, 12, 2, 20, 0, 0, 0, time.UTC)
	base := State{
		Now: start.Add(time.Hour), StartedAt: start, EndsAt: start.Add(4 * time.Hour),
		BudgetUSD: 2, DailyBudgetUSD: 5, Active: true, Status: "playing",
	}
	cases := []struct {
		name string
		mod  func(*State)
		want string
	}{
		{"healthy", func(*State) {}, ""},
		{"station budget", func(s *State) { s.SpentUSD = 1.99 }, "station budget spent"},
		{"daily budget", func(s *State) { s.DailySpentUSD = 5 }, "daily refill budget"},
		{"time limit", func(s *State) { s.Now = s.EndsAt }, "4-hour time limit"},
		{"moved away", func(s *State) { s.Active = false }, "another device"},
		{"moved away during grace", func(s *State) { s.Active = false; s.Now = start.Add(30 * time.Second) }, ""},
		{"paused long", func(s *State) { s.Status = "paused"; s.PausedSince = s.Now.Add(-16 * time.Minute) }, "paused for 15 minutes"},
		{"paused briefly", func(s *State) { s.Status = "paused"; s.PausedSince = s.Now.Add(-5 * time.Minute) }, ""},
		{"skips", func(s *State) { s.SkipStreak = 5 }, "5 skips in a row"},
		{"failed refills", func(s *State) { s.FailedRefillStreak = 3 }, "3 refills in a row failed"},
		{"money wins over everything", func(s *State) { s.SpentUSD = 2; s.SkipStreak = 9; s.Active = false }, "budget"},
	}
	for _, c := range cases {
		s := base
		c.mod(&s)
		stop, reason := ShouldStop(s)
		if (c.want == "") == stop || !strings.Contains(reason, c.want) {
			t.Errorf("%s: stop=%v reason=%q, want %q", c.name, stop, reason, c.want)
		}
	}
}

func TestRefillBudget(t *testing.T) {
	s := State{BudgetUSD: 2, SpentUSD: 1.9, DailyBudgetUSD: 5}
	if b := RefillBudget(s, 0.3); b < 0.099 || b > 0.101 {
		t.Errorf("budget = %v, want 0.10", b)
	}
}

func TestFilter(t *testing.T) {
	gap := 2
	r := Rules{AvoidArtists: []string{"Nope"}, ArtistGap: &gap}
	id := func(c string) string { return "spotify:track:" + strings.Repeat(c, 22) }
	picks := []Pick{
		{URI: id("g"), Artist: "recent", Title: "recently played"},
		{URI: id("a"), Artist: "Bonobo", Title: "1"},
		{URI: "spotify:album:" + strings.Repeat("b", 22), Artist: "X", Title: "album"},
		{URI: id("c"), Artist: "nope", Title: "avoided"},
		{URI: id("d"), Artist: "Bonobo", Title: "too soon"},
		{URI: id("e"), Artist: "Used", Title: "repeat"},
		{URI: id("f"), Artist: "Khruangbin", Title: "2"},
		{URI: id("a"), Artist: "Other", Title: "dup in batch"},
	}
	kept, dropped := Filter(picks, map[string]bool{id("e"): true}, []string{"Recent"}, r)
	if len(kept) != 2 || kept[0].Title != "1" || kept[1].Title != "2" {
		t.Errorf("kept = %+v", kept)
	}
	if len(dropped) != 6 {
		t.Errorf("dropped = %v", dropped)
	}
}

func TestPromptMentionsWhatMatters(t *testing.T) {
	s, _ := Parse([]byte(`{"name":"Haze","brief":"smoky trip-hop","seed_tracks":["x"],"rules":{"avoid_artists":["Moby"],"notes":"no live versions"}}`))
	p := Prompt(s, History{Pending: []string{"spotify:track:q"}, Used: 12}, 8, "LOOKUP-GUIDE")
	for _, want := range []string{"next 8 tracks", "smoky trip-hop", "Moby", "no live versions", "spotify:track:q", "used 12", "LOOKUP-GUIDE", "web search"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
}

// fakeClaude writes a script that prints body (a claude -p JSON result).
func fakeClaude(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "claude")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunnerParsesStructuredOutput(t *testing.T) {
	bin := fakeClaude(t, `cat <<'EOF'
{"type":"result","subtype":"success","is_error":false,"total_cost_usd":0.12,"result":"...","structured_output":{"tracks":[{"uri":"spotify:track:aaaaaaaaaaaaaaaaaaaaaa","artist":"A","title":"T","reason":"r"}]}}
EOF`)
	r := Runner{Claude: bin, Model: "sonnet", BudgetUSD: 0.3, Dir: t.TempDir()}
	res, err := r.Run(context.Background(), "prompt")
	if err != nil {
		t.Fatal(err)
	}
	if res.CostUSD != 0.12 || len(res.Picks) != 1 || res.Picks[0].Artist != "A" {
		t.Errorf("got %+v", res)
	}
}

func TestRunnerReportsCostOfFailures(t *testing.T) {
	bin := fakeClaude(t, `echo '{"type":"result","subtype":"error_max_budget_usd","is_error":true,"total_cost_usd":0.31,"result":"over budget"}'; exit 1`)
	r := Runner{Claude: bin, Model: "sonnet", BudgetUSD: 0.3, Dir: t.TempDir()}
	res, err := r.Run(context.Background(), "prompt")
	if err == nil || !strings.Contains(err.Error(), "error_max_budget_usd") || res.CostUSD != 0.31 {
		t.Errorf("res %+v err %v", res, err)
	}
}

func TestRunnerPassesSandboxFlags(t *testing.T) {
	out := filepath.Join(t.TempDir(), "args")
	bin := fakeClaude(t, `printf '%s\n' "$@" > `+out+`; echo '{"type":"result","subtype":"success","structured_output":{"tracks":[]}}'`)
	r := Runner{Claude: bin, Model: "haiku", BudgetUSD: 0.25, Dir: t.TempDir()}
	if _, err := r.Run(context.Background(), "the prompt"); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(out)
	for _, want := range []string{"--json-schema", "--max-budget-usd\n0.25", "--model\nhaiku", "--tools\nBash,WebSearch,WebFetch", "--strict-mcp-config", "--no-session-persistence", "Bash(spindle resolve:*)", "\nWebSearch\n", "\nWebFetch\n"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("args lack %q:\n%s", want, args)
		}
	}
	if strings.Contains(string(args), "Bash(spindle plan") || strings.Contains(string(args), "bypassPermissions") {
		t.Errorf("refills must not be allowed to change anything:\n%s", args)
	}
}

func TestRunnerCancelKillsProcessGroup(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "child-alive")
	// The fake claude starts a child that would write the marker later;
	// cancelling must kill the child too.
	bin := fakeClaude(t, `(sleep 2; touch `+marker+`) & sleep 30`)
	r := Runner{Claude: bin, Model: "sonnet", BudgetUSD: 0.3, Dir: t.TempDir()}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(200 * time.Millisecond); cancel() }()
	start := time.Now()
	_, err := r.Run(ctx, "p")
	if !errors.Is(err, context.Canceled) || time.Since(start) > 10*time.Second {
		t.Fatalf("err %v after %s", err, time.Since(start))
	}
	time.Sleep(2500 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Error("claude's child survived the cancel")
	}
}
