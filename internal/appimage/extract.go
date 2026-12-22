package appimage

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Extract runs `appimage --appimage-extract` in dir; the result is in
// dir/squashfs-root. It executes the AppImage runtime, so it is only used
// when the payload cannot be read directly. Replaceable in tests.
var Extract = func(ctx context.Context, appimage, dir string) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	// Run an executable copy by absolute path: the user's file may be
	// relative to another directory or lack the execute bit.
	exe := filepath.Join(dir, ".glx-extract.AppImage")
	if err := copyExecutable(appimage, exe); err != nil {
		return err
	}
	defer os.Remove(exe)
	cmd := exec.CommandContext(ctx, exe, "--appimage-extract")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("--appimage-extract: %w: %s", err, tail(out))
	}
	return nil
}

func tail(b []byte) string {
	if len(b) > 300 {
		b = b[len(b)-300:]
	}
	return string(b)
}

func copyExecutable(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
