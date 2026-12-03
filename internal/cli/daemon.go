package cli

import (
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/michaelyang12/tonearm/internal/config"
	"github.com/michaelyang12/tonearm/internal/daemon"
	"github.com/michaelyang12/tonearm/internal/soloist"
)

func (a *app) daemonCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "daemon",
		Short: "Run Soloist as a Spotify Connect device and keep stations going (runs until stopped)",
		Long: `Starts Soloist with the API key, restarts it if it dies, records what plays,
and refills the active station through claude -p. Stop it with Ctrl-C, or
systemctl --user stop tonearm when installed as a service. Only one daemon
runs at a time.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := a.config()
			if err != nil {
				return err
			}
			bin, err := soloist.Locate(cfg.SoloistPath, a.paths.DefaultSoloistPath())
			if err != nil {
				return err
			}
			key, err := config.APIKey(a.paths)
			if err != nil {
				return err
			}
			db, err := a.openDB()
			if err != nil {
				return err
			}
			d := &daemon.Daemon{Paths: a.paths, Cfg: cfg, DB: db, Output: a.stderr, Logf: a.logf, Now: a.now, TrackLookup: a.docs.TrackLookup}
			err = d.Run(cmd.Context(), key, bin)
			if errors.Is(err, daemon.ErrRunning) {
				return withFix(err, "tonearm doctor", "", exitTryLater)
			}
			return err
		},
	}
}

func (a *app) logf(format string, args ...any) {
	fmt.Fprintf(a.stderr, "%s tonearm: %s\n", a.now().Format(time.TimeOnly), fmt.Sprintf(format, args...))
}
