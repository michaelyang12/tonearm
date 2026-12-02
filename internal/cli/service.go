package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/michaelyang12/tonearm/internal/fsutil"
	"github.com/michaelyang12/tonearm/internal/soloist"
)

const unitName = "tonearm.service"

// unitFile is the systemd user unit. Exit 4 (expired build, missing key)
// and 75 (another daemon holds the lock) need a person, so systemd does
// not restart on them.
// The unit carries the PATH of whoever installed it: systemd's default
// lacks ~/go/bin and ~/.local/bin, where spindle and claude usually live.
func unitFile(exe, path string) string {
	return fmt.Sprintf(`[Unit]
Description=tonearm jukebox daemon (Spotify Soloist)
Documentation=https://github.com/michaelyang12/tonearm
After=pipewire.service wireplumber.service
Wants=pipewire.service

[Service]
ExecStart=%s daemon
Environment=PATH=%s
Restart=on-failure
RestartSec=5
RestartPreventExitStatus=%d %d

[Install]
WantedBy=default.target
`, exe, path, exitAuth, exitTryLater)
}

func (a *app) unitPath() (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "systemd", "user", unitName), nil
}

func systemctl(ctx context.Context, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "systemctl", append([]string{"--user"}, args...)...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (a *app) serviceCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "service",
		Short: "Run the daemon as a systemd user service (starts at boot, restarts on failure)",
		Long: `Manages ~/.config/systemd/user/tonearm.service.
Logs: journalctl --user -u tonearm -f. Stop: systemctl --user stop tonearm.
To start at boot without logging in, lingering must be on (loginctl enable-linger).`,
	}
	cmd.AddCommand(a.serviceInstallCmd(), a.serviceUninstallCmd(), a.serviceStatusCmd())
	return cmd
}

func (a *app) requireLinux() error {
	if runtime.GOOS != "linux" {
		return &cliError{err: errors.New("tonearm service needs systemd (Linux)"), note: "run tonearm daemon in a terminal instead", code: exitUnsupported}
	}
	return nil
}

func (a *app) serviceInstallCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "install",
		Short: "Write the unit, enable it and start it now",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if err := a.requireLinux(); err != nil {
				return err
			}
			ctx := c.Context()
			if _, err := soloist.Endpoint(a.paths.SoloistDataDir()); err == nil {
				if active, _ := systemctl(ctx, "is-active", unitName); active != "active" {
					return withFix(errors.New("a tonearm daemon is already running outside systemd"), "",
						"stop it first (Ctrl-C in its terminal), then rerun tonearm service install", exitTryLater)
				}
			}
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			if exe, err = filepath.EvalSymlinks(exe); err != nil {
				return err
			}
			path, err := a.unitPath()
			if err != nil {
				return err
			}
			if err := fsutil.WriteFileAtomic(path, []byte(unitFile(exe, os.Getenv("PATH"))), 0o644); err != nil {
				return err
			}
			for _, args := range [][]string{{"daemon-reload"}, {"enable", "--now", unitName}, {"restart", unitName}} {
				if out, err := systemctl(ctx, args...); err != nil {
					return fmt.Errorf("systemctl --user %s: %v: %s", strings.Join(args, " "), err, out)
				}
			}
			if a.jsonOut {
				return a.writeJSON(map[string]string{"unit": path, "exec": exe})
			}
			fmt.Fprintf(a.stdout, "installed and started %s (runs %s daemon)\nlogs: journalctl --user -u tonearm -f\n", path, exe)
			return nil
		},
	}
}

func (a *app) serviceUninstallCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "uninstall",
		Short: "Stop and disable the service and remove the unit",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if err := a.requireLinux(); err != nil {
				return err
			}
			path, err := a.unitPath()
			if err != nil {
				return err
			}
			ctx := c.Context()
			systemctl(ctx, "disable", "--now", unitName)
			if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			systemctl(ctx, "daemon-reload")
			return a.done("uninstall")
		},
	}
}

func (a *app) serviceStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show whether the service is installed, enabled and running",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if err := a.requireLinux(); err != nil {
				return err
			}
			path, err := a.unitPath()
			if err != nil {
				return err
			}
			ctx := c.Context()
			_, statErr := os.Stat(path)
			enabled, _ := systemctl(ctx, "is-enabled", unitName)
			active, _ := systemctl(ctx, "is-active", unitName)
			s := map[string]any{"installed": statErr == nil, "unit": path, "enabled": enabled, "active": active}
			if a.jsonOut {
				return a.writeJSON(s)
			}
			a.printFields("unit", path, "installed", yesNo(statErr == nil), "enabled", enabled, "active", active)
			return nil
		},
	}
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
