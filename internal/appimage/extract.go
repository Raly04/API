package appimage

import (
	"context"
	"fmt"
	"os/exec"
	"time"
)

// Extract runs `appimage --appimage-extract` in dir; the result is in
// dir/squashfs-root. It executes the AppImage runtime, so it is only used
// when the payload cannot be read directly. Replaceable in tests.
var Extract = func(ctx context.Context, appimage, dir string) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, appimage, "--appimage-extract")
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
