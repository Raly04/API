package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func clearEnv(t *testing.T, home string) {
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("GLX_APPS_DIR", "")
}

func TestPathsDefaults(t *testing.T) {
	clearEnv(t, "/h")
	p, err := PathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	want := Paths{
		AppsDir:         "/h/AppImages",
		ApplicationsDir: "/h/.local/share/applications",
		IconsDir:        "/h/.local/share/icons/hicolor",
		StateFile:       "/h/.local/share/glx/state.json",
		CacheDir:        "/h/.cache/glx",
	}
	if p != want {
		t.Fatalf("got %+v\nwant %+v", p, want)
	}
}

func TestPathsOverrides(t *testing.T) {
	clearEnv(t, "/h")
	t.Setenv("XDG_DATA_HOME", "/d")
	t.Setenv("XDG_CACHE_HOME", "/c")
	t.Setenv("GLX_APPS_DIR", "/apps")
	p, _ := PathsFromEnv()
	if p.AppsDir != "/apps" || p.ApplicationsDir != "/d/applications" || p.IconsDir != "/d/icons/hicolor" ||
		p.StateFile != "/d/glx/state.json" || p.CacheDir != "/c/glx" {
		t.Fatalf("got %+v", p)
	}
}

func TestPathsNoHome(t *testing.T) {
	clearEnv(t, "")
	if _, err := PathsFromEnv(); err == nil {
		t.Fatal("expected error without HOME")
	}
}

func TestLoadMissing(t *testing.T) {
	s, err := Load(filepath.Join(t.TempDir(), "state.json"))
	if err != nil || s.Version != 1 || s.Apps == nil || len(s.Apps) != 0 {
		t.Fatalf("s=%+v err=%v", s, err)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "state.json")
	at := time.Date(2026, 12, 22, 14, 36, 31, 0, time.UTC)
	s := &State{Version: 1, Apps: map[string]*App{"emdash": {
		Name: "Emdash", Path: "/a/emdash.AppImage", Desktop: "/d/glx-emdash.desktop",
		Icons: []string{"/i/glx-emdash.png"}, Version: "1.2.22", SHA256: "abc", InstalledAt: at,
		Source: &Source{Type: "github", Repo: "o/r", Asset: "*.AppImage", Release: "latest", Origin: "user"},
	}}}
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	a := got.Apps["emdash"]
	if a == nil || a.Name != "Emdash" || a.Path != "/a/emdash.AppImage" || a.Desktop != "/d/glx-emdash.desktop" ||
		len(a.Icons) != 1 || a.Version != "1.2.22" || a.SHA256 != "abc" || !a.InstalledAt.Equal(at) ||
		a.Source == nil || *a.Source != *s.Apps["emdash"].Source {
		t.Fatalf("got %+v", a)
	}
	raw, _ := os.ReadFile(p)
	for _, k := range []string{`"installed_at"`, `"sha256"`, `"origin"`} {
		if !contains(string(raw), k) {
			t.Errorf("json missing %s: %s", k, raw)
		}
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }

func TestSaveAtomic(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "state.json")
	if err := (&State{Version: 1, Apps: map[string]*App{}}).Save(p); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "state.json" {
		t.Fatalf("entries = %v", entries)
	}
}

func TestLoadRejectsFutureVersion(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	_ = os.WriteFile(p, []byte(`{"version":2,"apps":{}}`), 0o644)
	if _, err := Load(p); err == nil {
		t.Fatal("expected error")
	}
}

func TestLockExclusive(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	unlock, err := Lock(p)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan struct{})
	go func() {
		u2, err := Lock(p)
		if err == nil {
			u2()
		}
		close(got)
	}()
	select {
	case <-got:
		t.Fatal("second Lock did not block")
	case <-time.After(100 * time.Millisecond):
	}
	unlock()
	select {
	case <-got:
	case <-time.After(2 * time.Second):
		t.Fatal("second Lock never acquired")
	}
}
