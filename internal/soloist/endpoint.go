package soloist

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ErrNotRunning means Soloist has not written its WebSocket endpoint files:
// it is not running, or was started without --ws.
var ErrNotRunning = errors.New("soloist is not running")

// Endpoint returns the WebSocket address ("127.0.0.1:41234") that a running
// Soloist wrote to ws.addr and ws.port in its data directory.
func Endpoint(dataDir string) (string, error) {
	read := func(name string) (string, error) {
		b, err := os.ReadFile(filepath.Join(dataDir, name))
		if errors.Is(err, fs.ErrNotExist) {
			return "", ErrNotRunning
		}
		return strings.TrimSpace(string(b)), err
	}
	addr, err := read("ws.addr")
	if err != nil {
		return "", err
	}
	port, err := read("ws.port")
	if err != nil {
		return "", err
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return "", fmt.Errorf("bad port %q in %s", port, filepath.Join(dataDir, "ws.port"))
	}
	if addr == "" || addr == "0.0.0.0" || addr == "::" {
		addr = "127.0.0.1"
	}
	return net.JoinHostPort(addr, port), nil
}
