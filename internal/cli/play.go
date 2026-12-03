package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/michaelyang12/tonearm/internal/soloist"
	"github.com/michaelyang12/tonearm/internal/store"
)

func (a *app) playCmd() *cobra.Command {
	var playlist, album string
	var shuffle bool
	cmd := &cobra.Command{
		Use:   "play [<uri | URL | song>...]",
		Short: "Play a track, album, playlist or episode here; extra tracks are queued after it",
		Long: `Plays the first item and queues the rest (queued items must be tracks).
Items are Spotify URIs, open.spotify.com URLs, or songs by name. A name is
passed unchanged to spindle find, which looks in your library for free:
every word must appear in a track's title, artist or album, in any order
("blissed monsune" works). Several matches play only if spindle marks one
song exact; otherwise they are listed. A song your library lacks goes to a
headless Claude that searches the web and checks the ID (spindle resolve as
a last resort): a few cents, up to refill_budget_usd, and up to a minute or
two. --playlist and --album look up one of yours by name.
With no arguments and no flags, resumes playback.

Takes over playback from whatever device was playing.`,
		Example: `  tonearm play spotify:track:6Ga9n1uOhK1T1F1oTeNFMw
  tonearm play "kerala bonobo" "texas sun"
  tonearm play "a song you don't have yet"
  tonearm play --playlist "Sunday Slow" --shuffle`,
		RunE: func(c *cobra.Command, args []string) error {
			ctx := c.Context()
			uris, err := a.playTargets(ctx, args, playlist, album)
			if err != nil {
				return err
			}
			if len(uris) == 0 {
				if err := a.control(ctx, true, soloist.Cmd("play")); err != nil {
					return err
				}
				return a.done("play")
			}
			for _, u := range uris[1:] {
				if uriKind(u) != "track" {
					return usageError(c, fmt.Errorf("only tracks can be queued after the first item, got %s", u))
				}
			}
			cmds := []soloist.Command{}
			if c.Flags().Changed("shuffle") {
				cmds = append(cmds, soloist.Cmd("set_shuffle", "enabled", shuffle))
			}
			cmds = append(cmds, soloist.Cmd("play", "uri", uris[0]))
			for _, u := range uris[1:] {
				cmds = append(cmds, soloist.Cmd("add_to_queue", "uri", u))
			}
			if err := a.control(ctx, true, cmds...); err != nil {
				return err
			}
			a.recordQueued(uris[1:], "play")
			if a.jsonOut {
				return a.writeJSON(map[string]any{"playing": uris[0], "queued": orEmpty(uris[1:])})
			}
			fmt.Fprintf(a.stdout, "playing %s", uris[0])
			if n := len(uris) - 1; n > 0 {
				fmt.Fprintf(a.stdout, ", %d queued", n)
			}
			fmt.Fprintln(a.stdout)
			return nil
		},
	}
	cmd.Flags().StringVar(&playlist, "playlist", "", "play one of your playlists by name")
	cmd.Flags().StringVar(&album, "album", "", "play one of your saved albums by name")
	cmd.Flags().BoolVar(&shuffle, "shuffle", false, "turn shuffle on (--shuffle=false turns it off)")
	return cmd
}

// playTargets turns arguments and flags into URIs, in order.
func (a *app) playTargets(ctx context.Context, args []string, playlist, album string) ([]string, error) {
	var uris []string
	for _, pair := range [][2]string{{"playlist", playlist}, {"album", album}} {
		if pair[1] == "" {
			continue
		}
		u, err := a.findOne(ctx, pair[0], pair[1])
		if err != nil {
			return nil, err
		}
		uris = append(uris, u)
	}
	resolved, err := a.argsToURIs(ctx, args)
	if err != nil {
		return nil, err
	}
	return append(uris, resolved...), nil
}

// argsToURIs keeps URIs and URLs as they are. Anything else is a song as
// someone typed it: spindle find looks for it in the library (free), and
// what the library lacks goes to a headless Claude (web search, then
// spindle resolve), which costs a few cents. tonearm never rewrites the
// text.
func (a *app) argsToURIs(ctx context.Context, args []string) ([]string, error) {
	out := make([]string, len(args))
	for i, arg := range args {
		if u, ok := toURI(arg); ok {
			out[i] = u
			continue
		}
		if strings.TrimSpace(arg) == "" {
			return nil, &cliError{err: errors.New("an empty song name"), fix: "tonearm play --help", code: exitUsage}
		}
		u, found, err := a.findLibraryTrack(ctx, arg)
		if err != nil {
			return nil, err
		}
		if !found {
			if u, err = a.lookupTrack(ctx, arg); err != nil {
				return nil, err
			}
		}
		out[i] = u
	}
	return out, nil
}

func (a *app) queueCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "queue", Short: "Add tracks to the queue or list what is coming up"}
	var limit int
	ls := &cobra.Command{
		Use:   "ls",
		Short: "List upcoming tracks",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			cl, err := a.connect(c.Context(), true)
			if err != nil {
				return err
			}
			defer cl.Close()
			ev, err := cl.Queue(c.Context(), limit)
			if err != nil {
				return err
			}
			items := make([]trackJSON, 0, len(ev.Upcoming))
			rows := make([][]string, 0, len(ev.Upcoming))
			for _, q := range ev.Upcoming {
				t := toTrack(q.Item)
				t.Source = q.Source
				items = append(items, t)
				rows = append(rows, []string{q.Source, t.Artist, t.Name, t.URI})
			}
			if a.jsonOut {
				return a.writeJSON(newList(items, len(items), ""))
			}
			a.printTable([]string{"SOURCE", "ARTIST", "TITLE", "URI"}, rows)
			return nil
		},
	}
	ls.Flags().IntVar(&limit, "limit", 20, "how many upcoming tracks (0 for all)")
	add := &cobra.Command{
		Use:   "add <track uri | URL | song>...",
		Short: "Add tracks to the end of the queue",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			uris, err := a.argsToURIs(c.Context(), args)
			if err != nil {
				return err
			}
			cmds := make([]soloist.Command, 0, len(uris))
			for _, u := range uris {
				if uriKind(u) != "track" {
					return usageError(c, fmt.Errorf("only tracks can be queued, got %s", u))
				}
				cmds = append(cmds, soloist.Cmd("add_to_queue", "uri", u))
			}
			if err := a.control(c.Context(), false, cmds...); err != nil {
				return err
			}
			a.recordQueued(uris, "queue add")
			if a.jsonOut {
				return a.writeJSON(map[string]any{"queued": uris})
			}
			fmt.Fprintf(a.stdout, "queued %d\n", len(uris))
			return nil
		},
	}
	cmd.AddCommand(ls, add)
	return cmd
}

// recordQueued notes what tonearm queued; a failure here never fails the
// command, since the music is already queued.
func (a *app) recordQueued(uris []string, reason string) {
	if len(uris) == 0 {
		return
	}
	db, err := a.openDB()
	if err != nil {
		return
	}
	db.RecordQueued(store.URIsOnly(uris), reason, 0)
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
