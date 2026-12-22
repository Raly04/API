package integrate

import (
	"os"
	"os/exec"
	"path/filepath"

	"glx/internal/state"
)

// BinfmtDir is where the kernel lists binfmt_misc handlers. Replaceable in tests.
var BinfmtDir = "/proc/sys/fs/binfmt_misc"

// Wrapper returns "" when AppImages can be executed directly (binfmt
// registered), else "appimage-run" if available, else "".
func Wrapper() string {
	if _, err := os.Stat(filepath.Join(BinfmtDir, "appimage_type_2")); err == nil {
		return ""
	}
	if _, err := exec.LookPath("appimage-run"); err == nil {
		return "appimage-run"
	}
	return ""
}

// UpdateDesktopDatabase is the absolute path of update-desktop-database, set
// at build time (default.nix) so the menu refreshes even when the tool is not
// on PATH. Empty: look it up on PATH.
var UpdateDesktopDatabase = ""

// tool returns builtin when it is executable, else name looked up on PATH.
func tool(builtin, name string) (string, error) {
	if builtin != "" {
		if _, err := os.Stat(builtin); err == nil {
			return builtin, nil
		}
	}
	return exec.LookPath(name)
}

// RefreshCaches updates the desktop and icon caches; failures are ignored.
func RefreshCaches(p state.Paths) {
	if bin, err := tool(UpdateDesktopDatabase, "update-desktop-database"); err == nil {
		_ = exec.Command(bin, p.ApplicationsDir).Run()
	}
	if bin, err := exec.LookPath("gtk-update-icon-cache"); err == nil {
		if _, err := os.Stat(p.IconsDir); err == nil {
			_ = exec.Command(bin, "-f", "-t", p.IconsDir).Run()
		}
	}
}
