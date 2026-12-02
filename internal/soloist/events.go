package soloist

import "encoding/json"

// Entity is Soloist's envelope for tracks, albums, playlists, artists and
// episodes.
type Entity struct {
	URI         string      `json:"uri"`
	EntityType  string      `json:"entity_type"`
	Decorations Decorations `json:"decorations"`
}

type Decorations struct {
	Identity *struct {
		Name string `json:"name"`
	} `json:"identity,omitempty"`
	Parent *struct {
		Entity Entity `json:"entity"`
	} `json:"parent,omitempty"`
	Creators []struct {
		Entity Entity `json:"entity"`
	} `json:"creators,omitempty"`
	Playback *struct {
		DurationMS     int64    `json:"duration_ms"`
		ContentRatings []string `json:"content_ratings"`
	} `json:"playback,omitempty"`
}

func (e Entity) Name() string {
	if e.Decorations.Identity == nil {
		return ""
	}
	return e.Decorations.Identity.Name
}

// Artist is the first credited creator.
func (e Entity) Artist() (name, uri string) {
	if len(e.Decorations.Creators) == 0 {
		return "", ""
	}
	c := e.Decorations.Creators[0].Entity
	return c.Name(), c.URI
}

// Album is the parent entity's name (an album for a track).
func (e Entity) Album() string {
	if e.Decorations.Parent == nil {
		return ""
	}
	return e.Decorations.Parent.Entity.Name()
}

func (e Entity) DurationMS() int64 {
	if e.Decorations.Playback == nil {
		return 0
	}
	return e.Decorations.Playback.DurationMS
}

// Position anchors playback: PositionMS at server time TimestampMS, moving
// at Speed (0 while paused).
type Position struct {
	PositionMS  int64   `json:"position_ms"`
	TimestampMS int64   `json:"timestamp_ms"`
	Speed       float64 `json:"speed"`
}

// At interpolates the position at unix time nowMS.
func (p Position) At(nowMS int64) int64 {
	if p.Speed == 0 || nowMS <= p.TimestampMS {
		return p.PositionMS
	}
	return p.PositionMS + int64(float64(nowMS-p.TimestampMS)*p.Speed)
}

type QueueEntry struct {
	UID    string `json:"uid"`
	Source string `json:"source"` // context, queue or autoplay
	Item   Entity `json:"item"`
}

type Options struct {
	Shuffle       bool    `json:"shuffle"`
	Repeat        string  `json:"repeat"`
	PlaybackSpeed float64 `json:"playback_speed"`
}

// Event is any server-to-client message. Type says which fields are set.
type Event struct {
	Type string `json:"type"`

	// auth_state, device_changed
	LoggedIn   *bool  `json:"logged_in,omitempty"`
	IsActive   *bool  `json:"is_active,omitempty"`
	DeviceName string `json:"device_name,omitempty"`

	// playback_state, track_changed, playback_changed, context_changed,
	// position_sync, volume_changed, options_changed
	Status   string    `json:"status,omitempty"`
	Item     *Entity   `json:"item,omitempty"`
	Context  *Entity   `json:"context,omitempty"`
	Position *Position `json:"position,omitempty"`
	Volume   *int      `json:"volume,omitempty"`
	Options  *Options  `json:"options,omitempty"`

	// queue_changed
	Previous []QueueEntry `json:"previous,omitempty"`
	Upcoming []QueueEntry `json:"upcoming,omitempty"`

	// command_result, error
	Command string `json:"command,omitempty"`
	Message string `json:"message,omitempty"`

	// Raw is the message as received, for tracing.
	Raw json.RawMessage `json:"-"`
}

// Event types.
const (
	EvAuthState       = "auth_state"
	EvPlaybackState   = "playback_state"
	EvTrackChanged    = "track_changed"
	EvPlaybackChanged = "playback_changed"
	EvPositionSync    = "position_sync"
	EvQueueChanged    = "queue_changed"
	EvDeviceChanged   = "device_changed"
	EvContextChanged  = "context_changed"
	EvVolumeChanged   = "volume_changed"
	EvOptionsChanged  = "options_changed"
	EvCommandResult   = "command_result"
	EvError           = "error"
)
