// Package station holds radio stations: the spec an agent writes, when a
// station stops itself, and refills through a headless claude -p.
package station

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Spec is the station an agent writes for tonearm station start.
type Spec struct {
	Name  string `json:"name"`
	Brief string `json:"brief"`
	// SeedTracks are played first, in order: track URIs, open.spotify.com
	// URLs or "artist - title". tonearm stores them as URIs.
	SeedTracks []string `json:"seed_tracks"`
	Rules      Rules    `json:"rules,omitzero"`
}

type Rules struct {
	// AvoidArtists are never queued by refills (matched by name, any case).
	AvoidArtists []string `json:"avoid_artists,omitempty"`
	// ArtistGap is how many other artists must play between two tracks by
	// the same artist. Default 3.
	ArtistGap *int `json:"artist_gap,omitempty"`
	// NewRatio is roughly what share of refills should be music not in the
	// user's library, 0 to 1. Default 0.2.
	NewRatio *float64 `json:"new_ratio,omitempty"`
	// Notes is anything else for whoever picks refills.
	Notes string `json:"notes,omitempty"`
}

const (
	defaultArtistGap = 3
	defaultNewRatio  = 0.2
	maxSeeds         = 50
)

func (r Rules) Gap() int {
	if r.ArtistGap == nil {
		return defaultArtistGap
	}
	return *r.ArtistGap
}

func (r Rules) New() float64 {
	if r.NewRatio == nil {
		return defaultNewRatio
	}
	return *r.NewRatio
}

// Parse reads and validates a spec, refusing unknown fields so a typo in a
// rule is not silently ignored. Every problem is reported at once.
func Parse(data []byte) (Spec, error) {
	var s Spec
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return s, fmt.Errorf("station spec is not valid JSON: %w", err)
	}
	var problems []string
	s.Name = strings.TrimSpace(s.Name)
	s.Brief = strings.TrimSpace(s.Brief)
	if s.Name == "" {
		problems = append(problems, "name is required")
	}
	if s.Brief == "" {
		problems = append(problems, "brief is required: it is what refills follow")
	}
	if len(s.SeedTracks) == 0 {
		problems = append(problems, "seed_tracks needs at least one track")
	}
	if len(s.SeedTracks) > maxSeeds {
		problems = append(problems, fmt.Sprintf("seed_tracks has %d tracks; at most %d", len(s.SeedTracks), maxSeeds))
	}
	if g := s.Rules.ArtistGap; g != nil && (*g < 0 || *g > 20) {
		problems = append(problems, "rules.artist_gap must be 0-20")
	}
	if r := s.Rules.NewRatio; r != nil && (*r < 0 || *r > 1) {
		problems = append(problems, "rules.new_ratio must be between 0 and 1")
	}
	if len(problems) > 0 {
		return s, errors.New("invalid station spec: " + strings.Join(problems, "; "))
	}
	return s, nil
}

// JSON is the spec as stored.
func (s Spec) JSON() string {
	b, _ := json.Marshal(s)
	return string(b)
}
