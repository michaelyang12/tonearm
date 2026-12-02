package cli

import (
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/michaelyang12/tonearm/internal/soloist"
)

type trackJSON struct {
	URI        string `json:"uri"`
	Name       string `json:"name"`
	Artist     string `json:"artist"`
	ArtistURI  string `json:"artist_uri,omitempty"`
	Album      string `json:"album,omitempty"`
	DurationMS int64  `json:"duration_ms,omitempty"`
	Source     string `json:"source,omitempty"`
}

func toTrack(e soloist.Entity) trackJSON {
	artist, artistURI := e.Artist()
	return trackJSON{URI: e.URI, Name: e.Name(), Artist: artist, ArtistURI: artistURI, Album: e.Album(), DurationMS: e.DurationMS()}
}

type nowJSON struct {
	Status     string     `json:"status"`
	Active     bool       `json:"is_active"`
	Track      *trackJSON `json:"track"`
	PositionMS int64      `json:"position_ms"`
	Context    string     `json:"context,omitempty"`
	ContextURI string     `json:"context_uri,omitempty"`
	Volume     *int       `json:"volume,omitempty"`
	Shuffle    bool       `json:"shuffle"`
	Repeat     string     `json:"repeat,omitempty"`
}

func (a *app) nowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "now",
		Short: "Show what is playing",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			cl, err := a.connect(c.Context(), true)
			if err != nil {
				return err
			}
			defer cl.Close()
			ev, err := cl.State(c.Context())
			if err != nil {
				return err
			}
			n := nowJSON{Status: ev.Status, Volume: ev.Volume}
			if ev.IsActive != nil {
				n.Active = *ev.IsActive
			}
			if ev.Item != nil && ev.Item.URI != "" {
				t := toTrack(*ev.Item)
				n.Track = &t
			}
			if ev.Position != nil {
				n.PositionMS = ev.Position.At(a.now().UnixMilli())
				if n.Track != nil && n.Track.DurationMS > 0 {
					n.PositionMS = min(n.PositionMS, n.Track.DurationMS)
				}
			}
			if ev.Context != nil {
				n.Context, n.ContextURI = ev.Context.Name(), ev.Context.URI
			}
			if ev.Options != nil {
				n.Shuffle, n.Repeat = ev.Options.Shuffle, ev.Options.Repeat
			}
			if a.jsonOut {
				return a.writeJSON(n)
			}
			if n.Track == nil {
				fmt.Fprintf(a.stdout, "nothing playing (%s)\n", cmpOr(n.Status, "idle"))
				return nil
			}
			vol := ""
			if n.Volume != nil {
				vol = strconv.Itoa(*n.Volume) + "%"
			}
			here := "yes"
			if !n.Active {
				here = "no (another device is playing)"
			}
			a.printFields(
				"status", n.Status,
				"track", n.Track.Name,
				"artist", n.Track.Artist,
				"album", n.Track.Album,
				"position", clock(n.PositionMS)+" / "+clock(n.Track.DurationMS),
				"from", n.Context,
				"volume", vol,
				"on this device", here,
				"uri", n.Track.URI,
			)
			return nil
		},
	}
}
