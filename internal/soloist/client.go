package soloist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// ErrNotLoggedIn means nobody has selected the device in a Spotify app yet.
var ErrNotLoggedIn = errors.New("soloist is not logged in to Spotify")

// CommandError is Soloist's error event in reply to a command.
type CommandError struct {
	Command string
	Message string
}

func (e *CommandError) Error() string {
	return fmt.Sprintf("soloist refused %s: %s", e.Command, e.Message)
}

// Command is a client-to-server message. Fields holds the command's
// parameters (uri, position_ms, volume, enabled, limit).
type Command struct {
	Name   string
	Fields map[string]any
}

func (c Command) MarshalJSON() ([]byte, error) {
	m := map[string]any{"type": "command", "command": c.Name}
	for k, v := range c.Fields {
		m[k] = v
	}
	return json.Marshal(m)
}

// Cmd builds a command from name and key/value pairs.
func Cmd(name string, kv ...any) Command {
	c := Command{Name: name}
	if len(kv) > 0 {
		c.Fields = make(map[string]any, len(kv)/2)
		for i := 0; i+1 < len(kv); i += 2 {
			c.Fields[kv[i].(string)] = kv[i+1]
		}
	}
	return c
}

// Client is one WebSocket connection. Events arrive on Events() in order;
// Do and Query read from the same stream, so a caller uses one or the other
// at a time.
type Client struct {
	conn   *websocket.Conn
	events chan Event
	errMu  sync.Mutex
	err    error
	// Auth is the auth_state Soloist sent on connect.
	Auth Event
}

// Dial connects to endpoint ("127.0.0.1:port") and waits for the auth_state
// Soloist sends first.
func Dial(ctx context.Context, endpoint string) (*Client, error) {
	dctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(dctx, "ws://"+endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("connecting to soloist at %s: %w", endpoint, err)
	}
	conn.SetReadLimit(4 << 20)
	c := &Client{conn: conn, events: make(chan Event, 256)}
	go c.read(context.WithoutCancel(ctx))
	ev, err := c.wait(dctx, func(e Event) bool { return e.Type == EvAuthState })
	if err != nil {
		c.Close()
		return nil, fmt.Errorf("waiting for soloist's auth_state: %w", err)
	}
	c.Auth = ev
	return c, nil
}

func (c *Client) read(ctx context.Context) {
	defer close(c.events)
	for {
		_, data, err := c.conn.Read(ctx)
		if err != nil {
			c.errMu.Lock()
			c.err = err
			c.errMu.Unlock()
			return
		}
		var ev Event
		if json.Unmarshal(data, &ev) != nil {
			continue
		}
		ev.Raw = data
		c.events <- ev
	}
}

// Events streams every event until the connection closes.
func (c *Client) Events() <-chan Event { return c.events }

// Err is why the event stream ended.
func (c *Client) Err() error {
	c.errMu.Lock()
	defer c.errMu.Unlock()
	return c.err
}

func (c *Client) Close() error { return c.conn.Close(websocket.StatusNormalClosure, "") }

// LoggedIn reports the connect-time auth state.
func (c *Client) LoggedIn() bool { return c.Auth.LoggedIn != nil && *c.Auth.LoggedIn }

// Active reports whether Soloist was the active Connect device at connect.
func (c *Client) Active() bool { return c.Auth.IsActive != nil && *c.Auth.IsActive }

// Send writes a command without waiting for a reply.
func (c *Client) Send(ctx context.Context, cmd Command) error {
	data, err := json.Marshal(cmd)
	if err != nil {
		return err
	}
	return c.conn.Write(ctx, websocket.MessageText, data)
}

// Do sends a control command and waits until Soloist accepts it.
// Acceptance means dispatched, not done: playback events follow.
func (c *Client) Do(ctx context.Context, cmd Command) error {
	if err := c.Send(ctx, cmd); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ev, err := c.wait(ctx, func(e Event) bool {
		return e.Type == EvError || (e.Type == EvCommandResult && e.Command == cmd.Name)
	})
	if err != nil {
		return fmt.Errorf("%s: %w", cmd.Name, err)
	}
	if ev.Type == EvError {
		if strings.Contains(ev.Message, "authentication") {
			return ErrNotLoggedIn
		}
		return &CommandError{Command: cmd.Name, Message: ev.Message}
	}
	return nil
}

// Query sends a query command and returns the event of type want.
func (c *Client) Query(ctx context.Context, cmd Command, want string) (Event, error) {
	if err := c.Send(ctx, cmd); err != nil {
		return Event{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ev, err := c.wait(ctx, func(e Event) bool { return e.Type == EvError || e.Type == want })
	if err != nil {
		return Event{}, fmt.Errorf("%s: %w", cmd.Name, err)
	}
	if ev.Type == EvError {
		if strings.Contains(ev.Message, "authentication") {
			return Event{}, ErrNotLoggedIn
		}
		return Event{}, &CommandError{Command: cmd.Name, Message: ev.Message}
	}
	return ev, nil
}

// State asks for a playback_state snapshot.
func (c *Client) State(ctx context.Context) (Event, error) {
	return c.Query(ctx, Cmd("get_state"), EvPlaybackState)
}

// Queue asks for up to limit queue entries (0 for all).
func (c *Client) Queue(ctx context.Context, limit int) (Event, error) {
	return c.Query(ctx, Cmd("get_queue", "limit", limit), EvQueueChanged)
}

// wait reads events until match, skipping the rest.
func (c *Client) wait(ctx context.Context, match func(Event) bool) (Event, error) {
	for {
		select {
		case ev, ok := <-c.events:
			if !ok {
				if err := c.Err(); err != nil {
					return Event{}, fmt.Errorf("connection closed: %w", err)
				}
				return Event{}, errors.New("connection closed")
			}
			if match(ev) {
				return ev, nil
			}
		case <-ctx.Done():
			return Event{}, ctx.Err()
		}
	}
}

// Exec connects to the Soloist whose data directory is dataDir, runs cmds
// in order and disconnects. It needs Soloist to be logged in.
func Exec(ctx context.Context, dataDir string, cmds ...Command) error {
	ep, err := Endpoint(dataDir)
	if err != nil {
		return err
	}
	c, err := Dial(ctx, ep)
	if err != nil {
		return err
	}
	defer c.Close()
	if !c.LoggedIn() {
		return ErrNotLoggedIn
	}
	for _, cmd := range cmds {
		if err := c.Do(ctx, cmd); err != nil {
			return err
		}
	}
	return nil
}
