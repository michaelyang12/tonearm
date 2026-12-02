package cli

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/michaelyang12/tonearm/internal/soloist"
)

// connect opens a connection to the running Soloist. When needLogin is
// set, it fails unless someone has logged it in through Spotify Connect.
func (a *app) connect(ctx context.Context, needLogin bool) (*soloist.Client, error) {
	ep, err := soloist.Endpoint(a.paths.SoloistDataDir())
	if err != nil {
		return nil, err
	}
	c, err := soloist.Dial(ctx, ep)
	if err != nil {
		return nil, withFix(err, "tonearm doctor", "the daemon may have just restarted; try again", exitTryLater)
	}
	if needLogin && !c.LoggedIn() {
		c.Close()
		return nil, a.notLoggedIn(c.Auth.DeviceName)
	}
	return c, nil
}

func (a *app) notLoggedIn(device string) error {
	return withFix(soloist.ErrNotLoggedIn, "",
		fmt.Sprintf("open Spotify on a phone or computer on this network, pick the device %q once, then switch back if you like; the login is stored", device),
		exitAuth)
}

// control runs one command, taking over playback first when asked.
func (a *app) control(ctx context.Context, activate bool, cmds ...soloist.Command) error {
	c, err := a.connect(ctx, true)
	if err != nil {
		return err
	}
	defer c.Close()
	if activate && !c.Active() {
		if err := c.Do(ctx, soloist.Cmd("activate")); err != nil {
			return err
		}
	}
	for _, cmd := range cmds {
		if err := c.Do(ctx, cmd); err != nil {
			if errors.Is(err, soloist.ErrNotLoggedIn) {
				return a.notLoggedIn(c.Auth.DeviceName)
			}
			return err
		}
	}
	return nil
}

func (a *app) simpleCmd(use, short string, activate bool, cmd soloist.Command) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if err := a.control(c.Context(), activate, cmd); err != nil {
				return err
			}
			return a.done(cmd.Name)
		},
	}
}

func (a *app) done(what string) error {
	if a.jsonOut {
		return a.writeJSON(map[string]string{"done": what})
	}
	return nil
}

func (a *app) controlCmds() []*cobra.Command {
	return []*cobra.Command{
		a.simpleCmd("pause", "Pause playback", false, soloist.Cmd("pause")),
		a.simpleCmd("resume", "Resume playback here (takes over from another device)", true, soloist.Cmd("play")),
		a.simpleCmd("skip", "Skip to the next track", false, soloist.Cmd("skip_next")),
		a.simpleCmd("prev", "Go back to the previous track, or restart this one", false, soloist.Cmd("skip_prev")),
		a.volumeCmd(),
	}
}

func (a *app) volumeCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "volume <0-100>",
		Short: "Set the volume",
		Args:  cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			n, err := strconv.Atoi(strings.TrimSuffix(args[0], "%"))
			if err != nil || n < 0 || n > 100 {
				return usageError(c, fmt.Errorf("volume must be 0-100, got %q", args[0]))
			}
			if err := a.control(c.Context(), false, soloist.Cmd("set_volume", "volume", n)); err != nil {
				return err
			}
			return a.done("set_volume")
		},
	}
}
