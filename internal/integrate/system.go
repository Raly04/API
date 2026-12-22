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

// RefreshCaches updates the desktop and icon caches; failures are ignored.
func RefreshCaches(p state.Paths) {
	if bin, err := exec.LookPath("update-desktop-database"); err == nil {
		_ = exec.Command(bin, p.ApplicationsDir).Run()
	}
	if bin, err := exec.LookPath("gtk-update-icon-cache"); err == nil {
		if _, err := os.Stat(p.IconsDir); err == nil {
			_ = exec.Command(bin, "-f", "-t", p.IconsDir).Run()
		}
	}
}
