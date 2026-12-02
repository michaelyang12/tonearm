// Package config locates tonearm's files and reads its settings.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/michaelyang12/tonearm/internal/fsutil"
)

// DefaultDeviceName is the Spotify Connect name Soloist announces.
const DefaultDeviceName = "tonearm"

// APIKeyEnv overrides the API key file when set.
const APIKeyEnv = "SOLOIST_API_KEY"

// Paths locates tonearm's files: config under $XDG_CONFIG_HOME/tonearm
// (default ~/.config/tonearm), data under $XDG_DATA_HOME/tonearm (default
// ~/.local/share/tonearm) and Soloist's playback cache under
// $XDG_CACHE_HOME/tonearm (default ~/.cache/tonearm).
type Paths struct {
	ConfigDir string
	DataDir   string
	CacheDir  string
}

func DefaultPaths() (Paths, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Paths{}, err
	}
	dir := func(env string, def ...string) string {
		if v := os.Getenv(env); v != "" {
			return filepath.Join(v, "tonearm")
		}
		return filepath.Join(append([]string{home}, append(def, "tonearm")...)...)
	}
	return Paths{
		ConfigDir: dir("XDG_CONFIG_HOME", ".config"),
		DataDir:   dir("XDG_DATA_HOME", ".local", "share"),
		CacheDir:  dir("XDG_CACHE_HOME", ".cache"),
	}, nil
}

func (p Paths) ConfigFile() string { return filepath.Join(p.ConfigDir, "config.json") }

// APIKeyFile holds the Soloist API key and nothing else; it must be mode 600.
func (p Paths) APIKeyFile() string { return filepath.Join(p.ConfigDir, "soloist-api-key") }
func (p Paths) DBFile() string     { return filepath.Join(p.DataDir, "tonearm.db") }
func (p Paths) DaemonLock() string { return filepath.Join(p.DataDir, "daemon.lock") }

// SoloistDataDir is passed to soloist --data-dir: its stored login and the
// ws.addr/ws.port files the CLI reads to find the WebSocket.
func (p Paths) SoloistDataDir() string  { return filepath.Join(p.DataDir, "soloist") }
func (p Paths) SoloistCacheDir() string { return filepath.Join(p.CacheDir, "soloist") }

// DefaultSoloistPath is where tonearm looks for the binary when soloist_path
// is unset and soloist is not on PATH.
func (p Paths) DefaultSoloistPath() string { return filepath.Join(p.DataDir, "bin", "soloist") }

type Config struct {
	SoloistPath string `json:"soloist_path,omitempty"`
	SpindlePath string `json:"spindle_path,omitempty"`
	DeviceName  string `json:"device_name,omitempty"`
}

type Key struct {
	Name string
	Env  string
	Help string
}

var Keys = []Key{
	{Name: "soloist_path", Env: "TONEARM_SOLOIST_PATH", Help: "Path to the soloist binary (default: soloist on PATH, then <data dir>/bin/soloist)"},
	{Name: "spindle_path", Env: "TONEARM_SPINDLE_PATH", Help: "Path to the spindle binary (default: spindle on PATH)"},
	{Name: "device_name", Env: "TONEARM_DEVICE_NAME", Help: "Spotify Connect device name (default " + DefaultDeviceName + ")"},
}

func KeyNames() []string {
	names := make([]string, len(Keys))
	for i, k := range Keys {
		names[i] = k.Name
	}
	return names
}

func LookupKey(name string) (Key, bool) {
	i := slices.IndexFunc(Keys, func(k Key) bool { return k.Name == name })
	if i < 0 {
		return Key{}, false
	}
	return Keys[i], true
}

// LoadFile reads config.json only. A missing file is an empty config.
func LoadFile(p Paths) (Config, error) {
	var c Config
	data, err := os.ReadFile(p.ConfigFile())
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("reading %s: %w", p.ConfigFile(), err)
	}
	return c, nil
}

// Load reads config.json and applies TONEARM_* environment overrides.
func Load(p Paths) (Config, error) {
	c, err := LoadFile(p)
	if err != nil {
		return c, err
	}
	for _, k := range Keys {
		if v, ok := os.LookupEnv(k.Env); ok && v != "" {
			if c, err = c.With(k.Name, v); err != nil {
				return c, fmt.Errorf("%s: %w", k.Env, err)
			}
		}
	}
	return c, nil
}

func Save(p Paths, c Config) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(p.ConfigFile(), append(data, '\n'), 0o600)
}

func (c Config) Get(name string) (string, error) {
	switch name {
	case "soloist_path":
		return c.SoloistPath, nil
	case "spindle_path":
		return c.SpindlePath, nil
	case "device_name":
		return c.DeviceName, nil
	}
	return "", unknownKey(name)
}

// With returns a copy of c with one key set; an empty value unsets it.
func (c Config) With(name, value string) (Config, error) {
	value = strings.TrimSpace(value)
	switch name {
	case "soloist_path":
		c.SoloistPath = value
	case "spindle_path":
		c.SpindlePath = value
	case "device_name":
		c.DeviceName = value
	default:
		return c, unknownKey(name)
	}
	return c, nil
}

func (c Config) Device() string {
	if c.DeviceName == "" {
		return DefaultDeviceName
	}
	return c.DeviceName
}

func unknownKey(name string) error {
	return fmt.Errorf("unknown config key %q (keys: %s)", name, strings.Join(KeyNames(), ", "))
}
