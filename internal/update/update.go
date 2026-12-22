// Package update checks sources for new releases and replaces AppImages safely.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"glx/internal/appimage"
	"glx/internal/integrate"
	"glx/internal/source"
	"glx/internal/state"
)

// ErrNoSource marks apps without an update source.
var ErrNoSource = errors.New("no update source")

// Latester finds the latest release for a source (source.GitHub implements it).
type Latester interface {
	Latest(ctx context.Context, src state.Source) (source.Release, error)
}

// Result is the update status of one app.
type Result struct {
	ID, Installed, Latest string
	Available             bool
	Release               source.Release
	Err                   error
}

// Check queries the sources of ids (all apps when empty), sorted by id.
func Check(ctx context.Context, l Latester, st *state.State, ids []string) []Result {
	if len(ids) == 0 {
		for id := range st.Apps {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	out := make([]Result, 0, len(ids))
	for _, id := range ids {
		r := Result{ID: id}
		app, ok := st.Apps[id]
		switch {
		case !ok:
			r.Err = fmt.Errorf("%s: not installed", id)
		case app.Source == nil:
			r.Installed = app.Version
			r.Err = ErrNoSource
		default:
			r.Installed = app.Version
			rel, err := l.Latest(ctx, *app.Source)
			if err != nil {
				r.Err = err
			} else {
				r.Release, r.Latest = rel, rel.Version
				r.Available = source.Newer(app.Version, rel.Version)
			}
		}
		out = append(out, r)
	}
	return out
}

// Apply downloads r.Release and replaces the app's AppImage. Any failure
// before the final rename leaves the installed app and st untouched.
func Apply(ctx context.Context, p state.Paths, st *state.State, client *http.Client, r Result) error {
	app, ok := st.Apps[r.ID]
	if !ok {
		return fmt.Errorf("%s: not installed", r.ID)
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Minute}
	}
	part := filepath.Join(filepath.Dir(app.Path), "."+r.ID+".AppImage.part")
	sum, err := download(ctx, client, r.Release, part)
	if err == nil {
		err = verify(ctx, part, r.Release, sum)
	}
	var info *appimage.Info
	if err == nil {
		info, err = appimage.Inspect(ctx, part)
	}
	if err == nil {
		err = os.Rename(part, app.Path)
	}
	if err != nil {
		os.Remove(part)
		return fmt.Errorf("%s: update failed, installed version kept: %w", r.ID, err)
	}
	updated := *app
	if err := integrate.Integrate(p, r.ID, &updated, info); err != nil {
		return err
	}
	updated.Version, updated.SHA256, updated.InstalledAt = r.Release.Version, sum, time.Now().UTC()
	st.Apps[r.ID] = &updated
	integrate.RefreshCaches(p)
	return nil
}

func download(ctx context.Context, client *http.Client, rel source.Release, dst string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rel.AssetURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "glx")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download %s: %s", rel.AssetName, resp.Status)
	}
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), resp.Body)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	if rel.Size > 0 && n != rel.Size {
		return "", fmt.Errorf("download incomplete: got %d bytes, expected %d", n, rel.Size)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func verify(_ context.Context, part string, rel source.Release, sum string) error {
	if rel.SHA256 != "" && !strings.EqualFold(rel.SHA256, sum) {
		return fmt.Errorf("checksum mismatch: got %s, expected %s", sum, rel.SHA256)
	}
	if _, err := appimage.Check(part); err != nil {
		return errors.New("downloaded file is not an AppImage")
	}
	return os.Chmod(part, 0o755)
}
