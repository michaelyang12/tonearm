package soloist

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// Supervisor runs the soloist daemon and restarts it when it dies.
type Supervisor struct {
	Binary     string
	DeviceName string
	DataDir    string
	CacheDir   string
	// APIKey is passed on soloist's command line, its only input for it.
	// Never log it.
	APIKey string
	// Output receives soloist's stdout and stderr.
	Output io.Writer
	// Logf reports restarts.
	Logf func(format string, args ...any)
	// Sleep waits between restarts; tests replace it.
	Sleep func(context.Context, time.Duration) error
}

// args builds soloist's command line. The WebSocket is bound to loopback on
// a free port: it has no authentication.
func (s *Supervisor) args() []string {
	return []string{
		"--device-name", s.DeviceName,
		"--api-key", s.APIKey,
		"--ws", "127.0.0.1:0",
		"--data-dir", s.DataDir,
		"--cache-dir", s.CacheDir,
	}
}

// Run keeps soloist running until ctx is done or the build expires. ready,
// if not nil, receives the WebSocket endpoint after each (re)start.
func (s *Supervisor) Run(ctx context.Context, ready chan<- string) error {
	if s.Sleep == nil {
		s.Sleep = sleepCtx
	}
	if s.Logf == nil {
		s.Logf = func(string, ...any) {}
	}
	backoff := time.Second
	for {
		started := time.Now()
		err := s.runOnce(ctx, ready)
		if ctx.Err() != nil {
			return nil
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == ExitExpired {
			return ErrExpired
		}
		if time.Since(started) > time.Minute {
			backoff = time.Second
		}
		s.Logf("soloist exited (%v); restarting in %s", err, backoff)
		if err := s.Sleep(ctx, backoff); err != nil {
			return nil
		}
		backoff = min(backoff*2, time.Minute)
	}
}

func (s *Supervisor) runOnce(ctx context.Context, ready chan<- string) error {
	if err := os.MkdirAll(s.DataDir, 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(s.CacheDir, 0o700); err != nil {
		return err
	}
	// A crashed soloist leaves its endpoint files behind; the caller holds
	// the daemon lock, so no other soloist uses this data directory.
	for _, f := range []string{"ws.addr", "ws.port"} {
		os.Remove(filepath.Join(s.DataDir, f))
	}
	cmd := exec.CommandContext(ctx, s.Binary, s.args()...)
	cmd.Stdout, cmd.Stderr = s.Output, s.Output
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting soloist: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	if ready != nil {
		go s.announce(ctx, ready, done)
	}
	return <-done
}

// announce waits for soloist to write its endpoint files and sends the
// endpoint on ready.
func (s *Supervisor) announce(ctx context.Context, ready chan<- string, done <-chan error) {
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	deadline := time.After(30 * time.Second)
	for {
		select {
		case <-ctx.Done():
			return
		case <-deadline:
			s.Logf("soloist did not write ws.port within 30s")
			return
		case <-tick.C:
			if ep, err := Endpoint(s.DataDir); err == nil {
				select {
				case ready <- ep:
				case <-ctx.Done():
				}
				return
			}
		}
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
