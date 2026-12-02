// Package fakesoloist is a stand-in for Soloist's WebSocket API in tests.
package fakesoloist

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/coder/websocket"
)

// Server accepts commands like Soloist and records them. Control commands
// succeed when LoggedIn; add_to_queue appends to the queue and broadcasts
// queue_changed.
type Server struct {
	t   *testing.T
	srv *httptest.Server

	mu       sync.Mutex
	loggedIn bool
	active   bool
	commands []map[string]any
	upcoming []map[string]any
	conns    map[*websocket.Conn]bool
}

// Start serves on loopback and writes ws.addr and ws.port into dataDir, as
// Soloist does.
func Start(t *testing.T, dataDir string) *Server {
	t.Helper()
	s := &Server{t: t, loggedIn: true, active: true, conns: map[*websocket.Conn]bool{}}
	s.srv = httptest.NewServer(http.HandlerFunc(s.handle))
	t.Cleanup(s.srv.Close)
	host, port, _ := net.SplitHostPort(s.srv.Listener.Addr().String())
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dataDir, "ws.addr"), []byte(host+"\n"), 0o600)
	os.WriteFile(filepath.Join(dataDir, "ws.port"), []byte(port+"\n"), 0o600)
	return s
}

// Clients is how many connections are open.
func (s *Server) Clients() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.conns)
}

// Endpoint is "host:port".
func (s *Server) Endpoint() string { return s.srv.Listener.Addr().String() }

func (s *Server) SetLoggedIn(v bool) { s.mu.Lock(); s.loggedIn = v; s.mu.Unlock() }
func (s *Server) SetActive(v bool)   { s.mu.Lock(); s.active = v; s.mu.Unlock() }

// Commands returns the names of control commands received, in order.
func (s *Server) Commands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.commands))
	for i, c := range s.commands {
		out[i], _ = c["command"].(string)
		if u, ok := c["uri"].(string); ok {
			out[i] += " " + u
		}
	}
	return out
}

// Upcoming is the queue as URIs.
func (s *Server) Upcoming() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.upcoming))
	for i, q := range s.upcoming {
		out[i] = q["uid"].(string)
	}
	return out
}

// PopQueue plays the next queued track: removes it and broadcasts
// queue_changed.
func (s *Server) PopQueue() {
	s.mu.Lock()
	if len(s.upcoming) > 0 {
		s.upcoming = s.upcoming[1:]
	}
	s.mu.Unlock()
	s.Emit(s.queueEvent())
}

// Emit sends an event to every client.
func (s *Server) Emit(ev map[string]any) {
	data, _ := json.Marshal(ev)
	s.mu.Lock()
	conns := make([]*websocket.Conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		c.Write(context.Background(), websocket.MessageText, data)
	}
}

func (s *Server) auth() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]any{"type": "auth_state", "logged_in": s.loggedIn, "is_active": s.active, "device_name": "tonearm"}
}

func (s *Server) queueEvent() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	up := append([]map[string]any{}, s.upcoming...)
	return map[string]any{"type": "queue_changed", "previous": []any{}, "upcoming": up}
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ctx := context.Background()
	s.mu.Lock()
	s.conns[c] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.conns, c)
		s.mu.Unlock()
		c.CloseNow()
	}()
	send := func(v map[string]any) {
		data, _ := json.Marshal(v)
		c.Write(ctx, websocket.MessageText, data)
	}
	send(s.auth())
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			return
		}
		var cmd map[string]any
		if json.Unmarshal(data, &cmd) != nil {
			send(map[string]any{"type": "error", "message": "malformed"})
			continue
		}
		name, _ := cmd["command"].(string)
		s.mu.Lock()
		loggedIn := s.loggedIn
		s.mu.Unlock()
		switch {
		case name == "get_auth_state":
			send(s.auth())
		case !loggedIn:
			send(map[string]any{"type": "error", "message": "command requires authentication"})
		case name == "get_state":
			s.mu.Lock()
			active := s.active
			s.mu.Unlock()
			send(map[string]any{"type": "playback_state", "status": "playing", "is_active": active,
				"item": map[string]any{"uri": "spotify:track:now", "entity_type": "track", "decorations": map[string]any{
					"identity": map[string]any{"name": "Now Song"}, "playback": map[string]any{"duration_ms": 200000},
					"creators": []any{map[string]any{"entity": map[string]any{"uri": "spotify:artist:a", "decorations": map[string]any{"identity": map[string]any{"name": "Now Artist"}}}}}}},
				"position": map[string]any{"position_ms": 1000, "timestamp_ms": 0, "speed": 0}})
		case name == "get_queue":
			send(s.queueEvent())
		default:
			s.mu.Lock()
			s.commands = append(s.commands, cmd)
			if name == "activate" {
				s.active = true
			}
			if name == "add_to_queue" {
				u, _ := cmd["uri"].(string)
				s.upcoming = append(s.upcoming, map[string]any{"uid": u, "source": "queue", "item": map[string]any{"uri": u, "entity_type": "track"}})
			}
			s.mu.Unlock()
			send(map[string]any{"type": "command_result", "command": name})
			if name == "add_to_queue" {
				s.Emit(s.queueEvent())
			}
		}
	}
}
