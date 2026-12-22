// Package state holds glx's registry (the single source of truth for what
// glx installed) and the XDG paths it uses.
package state

import (
	"errors"
	"os"
	"path/filepath"
)

// Paths are the locations glx reads and writes.
type Paths struct {
	AppsDir         string // ~/AppImages or $GLX_APPS_DIR
	ApplicationsDir string // $XDG_DATA_HOME/applications
	IconsDir        string // $XDG_DATA_HOME/icons/hicolor
	StateFile       string // $XDG_DATA_HOME/glx/state.json
	CacheDir        string // $XDG_CACHE_HOME/glx
}

// PathsFromEnv computes Paths from HOME, XDG_DATA_HOME, XDG_CACHE_HOME and GLX_APPS_DIR.
func PathsFromEnv() (Paths, error) {
	home := os.Getenv("HOME")
	if home == "" {
		return Paths{}, errors.New("HOME is not set")
	}
	env := func(k, def string) string {
		if v := os.Getenv(k); v != "" {
			return v
		}
		return def
	}
	data := env("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	cache := env("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	return Paths{
		AppsDir:         env("GLX_APPS_DIR", filepath.Join(home, "AppImages")),
		ApplicationsDir: filepath.Join(data, "applications"),
		IconsDir:        filepath.Join(data, "icons", "hicolor"),
		StateFile:       filepath.Join(data, "glx", "state.json"),
		CacheDir:        filepath.Join(cache, "glx"),
	}, nil
}
