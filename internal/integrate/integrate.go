package integrate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/png" // register PNG for DecodeConfig
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"glx/internal/appimage"
	"glx/internal/desktop"
	"glx/internal/source"
	"glx/internal/state"
)

// Options tune Install.
type Options struct {
	ID     string        // override the derived id
	Keep   bool          // copy instead of move
	Source *state.Source // user-declared update source
}

// Install adds file to AppsDir, integrates it in the menu and records it in st.
// Nothing is touched until the file has been validated. The caller saves st.
func Install(ctx context.Context, p state.Paths, st *state.State, file string, opt Options) (string, error) {
	file, err := filepath.Abs(file)
	if err != nil {
		return "", err
	}
	if _, err := appimage.Check(file); err != nil {
		return "", err
	}
	info, err := appimage.Inspect(ctx, file)
	if err != nil {
		return "", err
	}
	id, name, err := ResolveID(info, file, opt.ID)
	if err != nil {
		return "", err
	}
	df, _ := desktop.Parse(info.Desktop) // already validated by ResolveID
	dest := filepath.Join(p.AppsDir, id+".AppImage")

	var keepSource *state.Source
	if old, ok := st.Apps[id]; ok {
		if old.Source != nil && old.Source.Origin == "user" {
			keepSource = old.Source
		}
		if old.Path != dest && old.Path != file {
			if err := Remove(p, st, id, false); err != nil {
				return "", err
			}
		}
	}
	if err := os.MkdirAll(p.AppsDir, 0o755); err != nil {
		return "", err
	}
	if file != dest {
		if err := place(file, dest, opt.Keep); err != nil {
			return "", err
		}
	}
	if err := os.Chmod(dest, 0o755); err != nil {
		return "", err
	}
	app := &state.App{Name: name, Path: dest}
	if prev, ok := st.Apps[id]; ok {
		app.Desktop, app.Icons = prev.Desktop, prev.Icons
	}
	if err := Integrate(p, id, app, info); err != nil {
		return "", err
	}
	if app.SHA256, err = FileSHA256(dest); err != nil {
		return "", err
	}
	app.Version, _ = df.Get(desktop.MainGroup, "X-AppImage-Version")
	if app.Version == "" {
		app.Version = info.AppStreamVersion
	}
	app.InstalledAt = time.Now().UTC()
	switch {
	case opt.Source != nil:
		app.Source = opt.Source
	case keepSource != nil:
		app.Source = keepSource
	default:
		if src, err := source.ParseUpdateInfo(info.UpdateInfo); err == nil {
			app.Source = src
		}
	}
	st.Apps[id] = app
	RefreshCaches(p)
	return id, nil
}

// ResolveID returns the id and display name for an AppImage: override if
// given, else the slug of the embedded Name=, else of the file name.
func ResolveID(info *appimage.Info, file, override string) (id, name string, err error) {
	df, err := desktop.Parse(info.Desktop)
	if err != nil {
		return "", "", fmt.Errorf("%s: embedded %s: %w", file, info.DesktopName, err)
	}
	name, _ = df.Get(desktop.MainGroup, "Name")
	id = override
	if id == "" {
		id = Slug(name)
	}
	if id == "" {
		id = Slug(strings.TrimSuffix(filepath.Base(file), filepath.Ext(file)))
	}
	if id == "" || Slug(id) != id {
		return "", "", fmt.Errorf("invalid id %q (allowed: a-z, 0-9, -)", id)
	}
	if name == "" {
		name = id
	}
	return id, name, nil
}

// place moves (or copies when keep) src to dest, through a temp file so dest
// is never partially written.
func place(src, dest string, keep bool) error {
	if !keep {
		if err := os.Rename(src, dest); err == nil {
			return nil
		}
	}
	tmp := filepath.Join(filepath.Dir(dest), "."+filepath.Base(dest)+".part")
	if err := copyFile(src, tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dest); err != nil {
		os.Remove(tmp)
		return err
	}
	if !keep {
		return os.Remove(src)
	}
	return nil
}

func copyFile(src, dst string) error {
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
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// FileSHA256 returns the hex sha256 of a file.
func FileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Integrate writes the .desktop file and icon for app (whose Path must be
// set) and records them in app.Desktop / app.Icons.
func Integrate(p state.Paths, id string, app *state.App, info *appimage.Info) error {
	df, err := desktop.Parse(info.Desktop)
	if err != nil {
		return err
	}
	desktop.RewriteExec(df, app.Path, Wrapper())
	df.Set(desktop.MainGroup, "Icon", "glx-"+id)
	df.Set(desktop.MainGroup, "X-Glx-Id", id)
	for _, k := range df.Keys(desktop.MainGroup) {
		if strings.HasPrefix(k, "X-AppImage-") && k != "X-AppImage-Version" {
			df.Delete(desktop.MainGroup, k)
		}
	}
	if err := os.MkdirAll(p.ApplicationsDir, 0o755); err != nil {
		return err
	}
	dpath := filepath.Join(p.ApplicationsDir, "glx-"+id+".desktop")
	if err := writeAtomic(dpath, df.Bytes(), 0o644); err != nil {
		return err
	}
	var icons []string
	if len(info.Icon) > 0 {
		size := "scalable"
		if info.IconExt != "svg" {
			size = "256x256"
			if cfg, _, err := image.DecodeConfig(bytes.NewReader(info.Icon)); err == nil {
				size = hicolorSize(max(cfg.Width, cfg.Height))
			}
		}
		ipath := filepath.Join(p.IconsDir, size, "apps", "glx-"+id+"."+info.IconExt)
		if err := os.MkdirAll(filepath.Dir(ipath), 0o755); err != nil {
			return err
		}
		if err := writeAtomic(ipath, info.Icon, 0o644); err != nil {
			return err
		}
		icons = append(icons, ipath)
	}
	for _, old := range app.Icons {
		if len(icons) == 0 || old != icons[0] {
			_ = os.Remove(old)
		}
	}
	if app.Desktop != "" && app.Desktop != dpath {
		_ = os.Remove(app.Desktop)
	}
	app.Desktop, app.Icons = dpath, icons
	return nil
}

// hicolorSizes are the PNG directories every hicolor index.theme declares;
// icons in other directories (e.g. 1024x1024) are never looked up.
var hicolorSizes = []int{16, 22, 24, 32, 36, 48, 64, 72, 96, 128, 192, 256, 512}

// hicolorSize returns the largest standard directory not above px (min 16).
// Desktops rescale the image, so the exact pixel size does not matter.
func hicolorSize(px int) string {
	best := hicolorSizes[0]
	for _, s := range hicolorSizes {
		if s <= px {
			best = s
		}
	}
	return fmt.Sprintf("%dx%d", best, best)
}

func writeAtomic(path string, data []byte, perm os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Remove deletes the AppImage (unless keepFile), its .desktop, icons and registry entry.
func Remove(p state.Paths, st *state.State, id string, keepFile bool) error {
	app, ok := st.Apps[id]
	if !ok {
		return fmt.Errorf("%s: not installed", id)
	}
	files := append([]string{app.Desktop}, app.Icons...)
	if !keepFile {
		files = append(files, app.Path)
	}
	for _, f := range files {
		if f == "" {
			continue
		}
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	delete(st.Apps, id)
	RefreshCaches(p)
	return nil
}
