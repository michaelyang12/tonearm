// Package soloist runs Spotify Soloist and talks to its local WebSocket API.
package soloist

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// DownloadsURL is where Spotify publishes builds. tonearm never bundles
// the binary: Spotify does not allow redistributing it.
const DownloadsURL = "https://developer.spotify.com/documentation/soloist/reference/downloads-and-updates"

// Lifetime is how long a build runs before it exits with ExitExpired.
const Lifetime = 90 * 24 * time.Hour

// ExitExpired is the daemon's exit code once its build has expired.
const ExitExpired = 10

// ErrNotFound means no soloist binary was found.
var ErrNotFound = errors.New("soloist binary not found")

// Locate returns the binary to run: configured, then PATH, then fallback.
func Locate(configured, fallback string) (string, error) {
	if configured != "" {
		if err := executable(configured); err != nil {
			return "", fmt.Errorf("soloist_path %s: %w", configured, err)
		}
		return configured, nil
	}
	if p, err := exec.LookPath("soloist"); err == nil {
		return p, nil
	}
	if executable(fallback) == nil {
		return fallback, nil
	}
	return "", ErrNotFound
}

func executable(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() || info.Mode().Perm()&0o111 == 0 {
		return errors.New("not an executable file")
	}
	return nil
}

// Build describes an installed binary from its --version line, e.g.
// "soloist 1.4.0.33 build 1796213020 (20261202) (gcedbef4d51) (linux/x86_64)".
type Build struct {
	Version string    `json:"version"`
	Built   time.Time `json:"built"`
	Expires time.Time `json:"expires"`
	Line    string    `json:"line"`
}

var (
	versionRe = regexp.MustCompile(`^soloist\s+(\S+)`)
	builtRe   = regexp.MustCompile(`\((\d{8})\)`)
)

// ParseVersion reads the --version line.
func ParseVersion(line string) (Build, error) {
	line = strings.TrimSpace(line)
	b := Build{Line: line}
	m := versionRe.FindStringSubmatch(line)
	if m == nil {
		return b, fmt.Errorf("unrecognised soloist --version output %q", line)
	}
	b.Version = m[1]
	if d := builtRe.FindStringSubmatch(line); d != nil {
		if t, err := time.Parse("20060102", d[1]); err == nil {
			b.Built = t
			b.Expires = t.Add(Lifetime)
		}
	}
	return b, nil
}

// Version runs path --version.
func Version(ctx context.Context, path string) (Build, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == ExitExpired {
		return Build{}, ErrExpired
	}
	if err != nil {
		return Build{}, fmt.Errorf("%s --version: %w", path, err)
	}
	first, _, _ := strings.Cut(string(out), "\n")
	return ParseVersion(first)
}

// ErrExpired means the installed build is past its 90 days.
var ErrExpired = errors.New("the soloist build has expired")
