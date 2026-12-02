package station

import (
	"fmt"
	"time"
)

// State is what the daemon knows about the active station when it decides
// whether the station should end itself.
type State struct {
	Now       time.Time
	StartedAt time.Time
	EndsAt    time.Time

	// Spend so far, and the caps.
	SpentUSD       float64
	BudgetUSD      float64
	DailySpentUSD  float64
	DailyBudgetUSD float64

	// Playback, as Soloist last reported it.
	Active      bool      // Soloist is the active Connect device
	Status      string    // playing, paused, buffering, idle
	PausedSince time.Time // zero unless paused or idle

	SkipStreak         int // latest plays skipped in a row
	FailedRefillStreak int // latest refills that failed or queued nothing
}

// Auto-stop thresholds.
const (
	// StartGrace lets a new station take over playback before "moved to
	// another device" counts.
	StartGrace = 90 * time.Second
	// MaxPause is how long a station waits while paused or idle.
	MaxPause = 15 * time.Minute
	// MaxSkipStreak skips in a row mean the station is not landing.
	MaxSkipStreak = 5
	// MaxFailedRefills in a row mean refills are broken (no claude, no
	// login, quota); stop rather than keep paying for failures.
	MaxFailedRefills = 3
	// MinRefillUSD is the least a refill needs to be worth starting.
	MinRefillUSD = 0.02
)

// ShouldStop decides whether the station ends now, and why. Money comes
// first, so nothing else can keep a station spending; then the time
// limit; then signs that nobody is listening; then signs it is not
// working.
func ShouldStop(s State) (bool, string) {
	switch {
	case s.BudgetUSD > 0 && s.BudgetUSD-s.SpentUSD < MinRefillUSD:
		return true, fmt.Sprintf("station budget spent ($%.2f of $%.2f)", s.SpentUSD, s.BudgetUSD)
	case s.DailyBudgetUSD > 0 && s.DailyBudgetUSD-s.DailySpentUSD < MinRefillUSD:
		return true, fmt.Sprintf("daily refill budget spent ($%.2f of $%.2f)", s.DailySpentUSD, s.DailyBudgetUSD)
	case !s.EndsAt.IsZero() && !s.Now.Before(s.EndsAt):
		return true, fmt.Sprintf("reached its %s time limit", roundHours(s.EndsAt.Sub(s.StartedAt)))
	case !s.Active && s.Now.Sub(s.StartedAt) >= StartGrace:
		return true, "playback moved to another device"
	case !s.PausedSince.IsZero() && s.Now.Sub(s.PausedSince) >= MaxPause:
		return true, fmt.Sprintf("%s for %d minutes", pausedWord(s.Status), int(MaxPause.Minutes()))
	case s.SkipStreak >= MaxSkipStreak:
		return true, fmt.Sprintf("%d skips in a row", s.SkipStreak)
	case s.FailedRefillStreak >= MaxFailedRefills:
		return true, fmt.Sprintf("%d refills in a row failed", s.FailedRefillStreak)
	}
	return false, ""
}

// RefillBudget is what the next refill may spend: the per-refill cap,
// limited by what is left of the station and daily budgets.
func RefillBudget(s State, perRefill float64) float64 {
	b := perRefill
	if s.BudgetUSD > 0 {
		b = min(b, s.BudgetUSD-s.SpentUSD)
	}
	if s.DailyBudgetUSD > 0 {
		b = min(b, s.DailyBudgetUSD-s.DailySpentUSD)
	}
	return max(b, 0)
}

func pausedWord(status string) string {
	if status == "idle" {
		return "nothing playing"
	}
	return "paused"
}

func roundHours(d time.Duration) string {
	h := d.Hours()
	if h == float64(int(h)) {
		return fmt.Sprintf("%d-hour", int(h))
	}
	return fmt.Sprintf("%.1f-hour", h)
}
