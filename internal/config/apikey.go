package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// ErrNoAPIKey means neither SOLOIST_API_KEY nor the key file is set.
var ErrNoAPIKey = errors.New("no Soloist API key")

// KeyFileError means the key file exists but is unsafe or unreadable.
type KeyFileError struct {
	Path string
	Mode fs.FileMode
	Err  error
}

func (e *KeyFileError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("Soloist API key file %s: %v", e.Path, e.Err)
	}
	return fmt.Sprintf("Soloist API key file %s is readable by others (mode %04o); it must be 0600", e.Path, e.Mode.Perm())
}

// APIKeySource says where the key would come from without reading it, for
// doctor: "env", "file", or "" when there is none. It returns a
// *KeyFileError when the file is unsafe.
func APIKeySource(p Paths) (string, error) {
	if os.Getenv(APIKeyEnv) != "" {
		return "env", nil
	}
	info, err := os.Stat(p.APIKeyFile())
	if errors.Is(err, fs.ErrNotExist) {
		return "", ErrNoAPIKey
	}
	if err != nil {
		return "", &KeyFileError{Path: p.APIKeyFile(), Err: err}
	}
	if info.Mode().Perm()&0o077 != 0 {
		return "", &KeyFileError{Path: p.APIKeyFile(), Mode: info.Mode()}
	}
	if info.Size() == 0 {
		return "", &KeyFileError{Path: p.APIKeyFile(), Err: errors.New("file is empty")}
	}
	return "file", nil
}

// APIKey returns the key for starting Soloist. Callers must never print,
// log or persist it.
func APIKey(p Paths) (string, error) {
	if v := strings.TrimSpace(os.Getenv(APIKeyEnv)); v != "" {
		return v, nil
	}
	if _, err := APIKeySource(p); err != nil {
		return "", err
	}
	data, err := os.ReadFile(p.APIKeyFile())
	if err != nil {
		return "", &KeyFileError{Path: p.APIKeyFile(), Err: err}
	}
	key := strings.TrimSpace(string(data))
	if key == "" {
		return "", &KeyFileError{Path: p.APIKeyFile(), Err: errors.New("file is empty")}
	}
	return key, nil
}
