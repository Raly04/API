package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Source is where updates for an app come from.
type Source struct {
	Type    string `json:"type"`    // "github"
	Repo    string `json:"repo"`    // owner/repo
	Asset   string `json:"asset"`   // glob pattern, may be empty
	Release string `json:"release"` // tag name or "latest"
	Origin  string `json:"origin"`  // "embedded" or "user"
}

// App is one installed AppImage.
type App struct {
	Name        string    `json:"name"`
	Path        string    `json:"path"`
	Desktop     string    `json:"desktop"`
	Icons       []string  `json:"icons"`
	Version     string    `json:"version"`
	SHA256      string    `json:"sha256"`
	InstalledAt time.Time `json:"installed_at"`
	Source      *Source   `json:"source,omitempty"`
}

// State is the registry.
type State struct {
	Version int             `json:"version"`
	Apps    map[string]*App `json:"apps"`
}

const currentVersion = 1

// Load reads the registry; a missing file gives an empty registry.
func Load(path string) (*State, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &State{Version: currentVersion, Apps: map[string]*App{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var s State
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if s.Version != currentVersion {
		return nil, fmt.Errorf("%s: unsupported registry version %d", path, s.Version)
	}
	if s.Apps == nil {
		s.Apps = map[string]*App{}
	}
	return &s, nil
}

// Save writes the registry atomically.
func (s *State) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(data, '\n')); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// Lock takes an exclusive lock on path+".lock" until unlock is called.
func Lock(path string) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path+".lock", os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}
