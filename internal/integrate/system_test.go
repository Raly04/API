package integrate

import (
	"os"
	"path/filepath"
	"testing"

	"glx/internal/state"
)

// A build-time tool path is used even when the tool is not on PATH
// (NixOS without desktop-file-utils installed).
func TestRefreshCachesUsesBuiltInDesktopDatabase(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "called")
	tool := filepath.Join(dir, "update-desktop-database")
	script := "#!/bin/sh\necho \"$@\" > " + marker + "\n"
	if err := os.WriteFile(tool, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	old := UpdateDesktopDatabase
	UpdateDesktopDatabase = tool
	t.Cleanup(func() { UpdateDesktopDatabase = old })
	t.Setenv("PATH", t.TempDir()) // empty: the tool cannot be found there

	apps := filepath.Join(dir, "applications")
	RefreshCaches(state.Paths{ApplicationsDir: apps, IconsDir: filepath.Join(dir, "icons")})

	got, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("update-desktop-database was not run: %v", err)
	}
	if string(got) != apps+"\n" {
		t.Errorf("args = %q, want %q", got, apps+"\n")
	}
}
