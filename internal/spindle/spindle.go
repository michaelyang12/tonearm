// Package spindle runs the installed spindle CLI for library data. tonearm
// only reads through it; it never opens spindle's database itself.
package spindle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
)

// InstallHint tells the user how to get spindle.
const InstallHint = "go install github.com/michaelyang12/spindle@latest (or brew install --cask michaelyang12/tap/spindle)"

// ErrNotInstalled means the spindle binary is not on PATH.
var ErrNotInstalled = errors.New("spindle is not installed")

// Error is a failed spindle command with its JSON error envelope.
type Error struct {
	Args     []string
	ExitCode int
	Message  string `json:"error"`
	Fix      string `json:"fix"`
	Note     string `json:"note"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("spindle %s: %s (exit %d)", strings.Join(e.Args, " "), e.Message, e.ExitCode)
}

// TryLater reports whether spindle asked to back off (exit 75).
func (e *Error) TryLater() bool { return e.ExitCode == 75 }

// CLI runs spindle. Path empty means "spindle" on PATH.
type CLI struct {
	Path string
}

func (c CLI) bin() (string, error) {
	name := c.Path
	if name == "" {
		name = "spindle"
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return "", ErrNotInstalled
	}
	return p, nil
}

// run runs spindle with args and returns stdout. Failures come back as
// *Error, decoded from spindle's --json error envelope when present. It is
// unexported on purpose: tonearm reads spindle only through JSON, never its
// tables, whose layout is for people and can change.
func (c CLI) run(ctx context.Context, args ...string) ([]byte, error) {
	bin, err := c.bin()
	if err != nil {
		return nil, err
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		e := &Error{Args: args, ExitCode: ee.ExitCode()}
		if json.Unmarshal(lastLine(stderr.Bytes()), e) != nil || e.Message == "" {
			e.Message = strings.TrimSpace(stderr.String())
		}
		return nil, e
	}
	if err != nil {
		return nil, err
	}
	return stdout.Bytes(), nil
}

// JSON runs spindle with args plus --json and decodes stdout into v. It is
// how tonearm reads anything from spindle.
func (c CLI) JSON(ctx context.Context, v any, args ...string) error {
	out, err := c.run(ctx, append(slices.Clip(args), "--json")...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(out, v); err != nil {
		return fmt.Errorf("spindle %s: decoding output: %w", strings.Join(args, " "), err)
	}
	return nil
}

// Version returns spindle's version string.
func (c CLI) Version(ctx context.Context) (string, error) {
	out, err := c.run(ctx, "--version")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(out)), "spindle version")), nil
}

func lastLine(b []byte) []byte {
	b = bytes.TrimSpace(b)
	if i := bytes.LastIndexByte(b, '\n'); i >= 0 {
		return b[i+1:]
	}
	return b
}
