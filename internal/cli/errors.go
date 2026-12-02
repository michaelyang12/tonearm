package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/michaelyang12/tonearm/internal/config"
	"github.com/michaelyang12/tonearm/internal/soloist"
	"github.com/michaelyang12/tonearm/internal/spindle"
	"github.com/michaelyang12/tonearm/internal/station"
	"github.com/michaelyang12/tonearm/internal/store"
)

// Exit codes, matching spindle's so an agent handles both the same way.
const (
	exitError       = 1  // anything else
	exitUsage       = 2  // bad arguments or flags; see --help
	exitNotFound    = 3  // nothing matched, or nothing running
	exitAuth        = 4  // configuration or login needed
	exitUnsupported = 69 // not available on this platform
	exitTryLater    = 75 // back off and retry later
)

// cliError attaches the command that resolves an error, a note and the
// exit code.
type cliError struct {
	err  error
	fix  string
	note string
	code int
}

func (e *cliError) Error() string { return e.err.Error() }
func (e *cliError) Unwrap() error { return e.err }

func withFix(err error, fix, note string, code int) error {
	if err == nil {
		return nil
	}
	return &cliError{err: err, fix: fix, note: note, code: code}
}

// usageError marks a bad invocation; the fix is the command's help.
func usageError(cmd *cobra.Command, err error) error {
	return &cliError{err: err, fix: cmd.CommandPath() + " --help", code: exitUsage}
}

type errorJSON struct {
	Error string `json:"error"`
	Fix   string `json:"fix,omitempty"`
	Note  string `json:"note,omitempty"`
	Code  int    `json:"exit_code"`
}

// keyFileFix opens the key file in an editor with a private umask, so the
// key never passes through the shell or its history. It works in any shell.
const keyFileFix = `mkdir -p ~/.config/tonearm && (umask 077; ${EDITOR:-nano} ~/.config/tonearm/soloist-api-key)`

// explain maps an error to the command that fixes it, a note and an exit code.
func explain(err error) errorJSON {
	out := errorJSON{Error: err.Error(), Code: exitError}
	var ce *cliError
	var se *spindle.Error
	var kf *config.KeyFileError
	switch {
	case errors.As(err, &ce):
		out.Fix, out.Note = ce.fix, ce.note
		if ce.code != 0 {
			out.Code = ce.code
		}
	case errors.Is(err, config.ErrNoAPIKey):
		out.Fix = keyFileFix
		out.Note = "run it in a terminal, paste the key from developer.spotify.com/dashboard/soloist, save; or set " + config.APIKeyEnv
		out.Code = exitAuth
	case errors.As(err, &kf):
		out.Fix = "chmod 600 " + kf.Path
		out.Code = exitAuth
	case errors.Is(err, soloist.ErrNotFound):
		out.Fix = "tonearm config set soloist_path <path to soloist>"
		out.Note = "download the build for this machine from " + soloist.DownloadsURL
		out.Code = exitNotFound
	case errors.Is(err, soloist.ErrExpired):
		out.Note = "Soloist builds stop working 90 days after they are built; download a new one from " + soloist.DownloadsURL
		out.Code = exitAuth
	case errors.Is(err, soloist.ErrNotRunning):
		out.Fix = "tonearm daemon"
		out.Note = "or, if it is installed as a service: systemctl --user start tonearm"
		out.Code = exitNotFound
	case errors.Is(err, soloist.ErrNotLoggedIn):
		out.Note = "open Spotify on a phone or computer on this network and pick the tonearm device once; the login is stored"
		out.Code = exitAuth
	case errors.Is(err, store.ErrNoStation):
		out.Fix = "tonearm station ls"
		out.Code = exitNotFound
	case errors.Is(err, station.ErrNoClaude):
		out.Fix = "tonearm config set claude_path <path to claude>"
		out.Code = exitNotFound
	case errors.Is(err, spindle.ErrNotInstalled):
		out.Fix = spindle.InstallHint
		out.Code = exitNotFound
	case errors.As(err, &se):
		out.Fix, out.Note = se.Fix, se.Note
		if se.TryLater() {
			out.Code = exitTryLater
		}
	}
	return out
}

func (a *app) printError(err error) int {
	e := explain(err)
	if a.jsonOut {
		enc := json.NewEncoder(a.stderr)
		enc.SetEscapeHTML(false)
		enc.Encode(e)
		return e.Code
	}
	for _, l := range strings.Split(e.Error, "\n") {
		fmt.Fprintln(a.stderr, "error: "+l)
	}
	if e.Note != "" {
		fmt.Fprintln(a.stderr, "note: "+e.Note)
	}
	if e.Fix != "" {
		fmt.Fprintln(a.stderr, "fix: "+e.Fix)
	}
	return e.Code
}
