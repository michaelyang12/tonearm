package station

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ErrNoClaude means the claude CLI is not installed.
var ErrNoClaude = errors.New("claude CLI not found (station refills need Claude Code)")

// RefillTools are the only built-in tools a refill has: Bash for spindle,
// and the web for picking new music and finding its track IDs.
const RefillTools = "Bash,WebSearch,WebFetch"

// AllowedTools are what a refill may use without asking (it cannot ask,
// so anything else is refused): spindle's local, read-only commands and
// resolve, web search, and fetching any page. Nothing here changes the
// user's library, so what a fetched page says can at worst skew picks.
var AllowedTools = []string{
	"Bash(spindle profile:*)",
	"Bash(spindle top:*)",
	"Bash(spindle find:*)",
	"Bash(spindle tag ls:*)",
	"Bash(spindle show:*)",
	"Bash(spindle sql:*)",
	"Bash(spindle schema:*)",
	"Bash(spindle resolve:*)",
	"WebSearch",
	"WebFetch",
}

// Runner runs one refill through a headless, sandboxed claude -p.
type Runner struct {
	Claude    string        // path to claude
	Model     string        // e.g. sonnet
	BudgetUSD float64       // --max-budget-usd for this call
	Dir       string        // empty working directory: no project settings or CLAUDE.md
	Timeout   time.Duration // default 4 minutes
	// Env is the environment; nil means the daemon's.
	Env []string
}

// Result is a refill's picks and what it cost.
type Result struct {
	Picks   []Pick
	CostUSD float64
}

// LocateClaude returns the configured claude, or claude on PATH.
func LocateClaude(configured string) (string, error) {
	name := configured
	if name == "" {
		name = "claude"
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return "", ErrNoClaude
	}
	return p, nil
}

func (r Runner) args(prompt string) []string {
	return append([]string{
		"-p", prompt,
		"--output-format", "json",
		"--json-schema", RefillSchema,
		"--model", r.Model,
		"--max-budget-usd", strconv.FormatFloat(r.BudgetUSD, 'f', 2, 64),
		"--tools", RefillTools,
		"--strict-mcp-config",
		"--setting-sources", "project",
		"--no-session-persistence",
		"--allowedTools",
	}, AllowedTools...)
}

type claudeResult struct {
	Type       string  `json:"type"`
	Subtype    string  `json:"subtype"`
	IsError    bool    `json:"is_error"`
	Result     string  `json:"result"`
	CostUSD    float64 `json:"total_cost_usd"`
	Structured *struct {
		Tracks []Pick `json:"tracks"`
	} `json:"structured_output"`
}

// Run asks for picks. Cancelling ctx kills claude and everything it
// started (its whole process group). The cost is returned even on error,
// so budgets count failed refills too.
func (r Runner) Run(ctx context.Context, prompt string) (Result, error) {
	timeout := r.Timeout
	if timeout == 0 {
		timeout = 4 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := os.MkdirAll(r.Dir, 0o700); err != nil {
		return Result{}, err
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, r.Claude, r.args(prompt)...)
	cmd.Dir = r.Dir
	cmd.Env = r.Env
	cmd.Stdin = nil
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	runErr := cmd.Run()
	if ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return Result{}, fmt.Errorf("refill timed out after %s", timeout)
		}
		return Result{}, context.Canceled
	}
	var out claudeResult
	if err := json.Unmarshal(lastJSON(stdout.Bytes()), &out); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if runErr != nil {
			return Result{}, fmt.Errorf("claude -p failed: %v: %s", runErr, clip(msg, 300))
		}
		return Result{}, fmt.Errorf("claude -p printed no result: %s", clip(msg, 300))
	}
	res := Result{CostUSD: out.CostUSD}
	if out.IsError || out.Subtype != "success" {
		return res, fmt.Errorf("claude -p ended with %s: %s", cmpOr(out.Subtype, "an error"), clip(out.Result, 300))
	}
	if out.Structured == nil {
		return res, errors.New("claude -p returned no structured output")
	}
	res.Picks = out.Structured.Tracks
	return res, nil
}

// lastJSON returns the last line that looks like a JSON object.
func lastJSON(b []byte) []byte {
	lines := bytes.Split(bytes.TrimSpace(b), []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		if l := bytes.TrimSpace(lines[i]); bytes.HasPrefix(l, []byte("{")) {
			return l
		}
	}
	return b
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func cmpOr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
