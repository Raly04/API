// Package appimage reads AppImage metadata (desktop file, icon, update
// information) without executing the AppImage.
package appimage

import (
	"bytes"
	"context"
	"debug/elf"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/CalebQ42/squashfs"

	"glx/internal/desktop"
)

// ErrNotAppImage is returned for files without the AppImage magic.
var ErrNotAppImage = errors.New("not an AppImage")

// Info is what glx needs from an AppImage.
type Info struct {
	Type         int
	UpdateInfo   string
	DesktopName  string
	Desktop      []byte
	Icon         []byte
	IconExt      string // "png" or "svg"
	// AppStreamVersion is the newest <release version> of the AppStream
	// metainfo, "" when absent or unreadable.
	AppStreamVersion string
	UsedFallback     bool
}

// Check verifies the ELF and AppImage magic and returns the AppImage type (1 or 2).
func Check(p string) (int, error) {
	f, err := os.Open(p)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var h [11]byte
	if _, err := io.ReadFull(f, h[:]); err != nil {
		return 0, fmt.Errorf("%s: %w", p, ErrNotAppImage)
	}
	if !bytes.Equal(h[:4], []byte("\x7fELF")) || h[8] != 'A' || h[9] != 'I' || (h[10] != 1 && h[10] != 2) {
		return 0, fmt.Errorf("%s: %w", p, ErrNotAppImage)
	}
	return int(h[10]), nil
}

// PayloadOffset returns the end of the ELF runtime (e_shoff + e_shentsize*e_shnum).
func PayloadOffset(p string) (int64, error) {
	f, err := os.Open(p)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var h [64]byte
	if _, err := io.ReadFull(f, h[:]); err != nil {
		return 0, err
	}
	if h[4] != 2 || h[5] != 1 {
		return 0, errors.New("only ELF64 little-endian AppImages are supported")
	}
	le := binary.LittleEndian
	shoff := le.Uint64(h[40:])
	shentsize := uint64(le.Uint16(h[58:]))
	shnum := uint64(le.Uint16(h[60:]))
	return int64(shoff + shentsize*shnum), nil
}

// UpdateInfo returns the .upd_info section with NULs trimmed, "" when absent.
func UpdateInfo(p string) (string, error) {
	f, err := elf.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	s := f.Section(".upd_info")
	if s == nil {
		return "", nil
	}
	data, err := s.Data()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(strings.Trim(string(data), "\x00")), nil
}

// Inspect reads the desktop file, icon and update info of an AppImage.
// It reads the squashfs payload directly and falls back to Extract.
func Inspect(ctx context.Context, p string) (*Info, error) {
	typ, err := Check(p)
	if err != nil {
		return nil, err
	}
	info := &Info{Type: typ}
	if typ == 2 {
		if info.UpdateInfo, err = UpdateInfo(p); err != nil {
			return nil, err
		}
		if err := readSquashfs(p, info); err == nil {
			return info, nil
		}
	}
	if err := readExtracted(ctx, p, info); err != nil {
		return nil, fmt.Errorf("%s: cannot read AppImage contents: %w", p, err)
	}
	info.UsedFallback = true
	return info, nil
}

func readSquashfs(p string, info *Info) error {
	off, err := PayloadOffset(p)
	if err != nil {
		return err
	}
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	r, err := squashfs.NewReaderAtOffset(f, off)
	if err != nil {
		return err
	}
	read := func(name string) ([]byte, error) {
		for range 8 { // follow symlinks, bounded
			fl, err := r.OpenFile(name)
			if err != nil {
				return nil, err
			}
			if !fl.IsSymlink() {
				fl.Close()
				return r.ReadFile(name)
			}
			target := fl.SymlinkPath()
			fl.Close()
			name = path.Clean(path.Join(path.Dir(name), target))
			name = strings.TrimPrefix(name, "/")
		}
		return nil, errors.New("too many symlinks")
	}
	return fill(info, r.FS, read)
}

func readExtracted(ctx context.Context, p string, info *Info) error {
	dir, err := os.MkdirTemp("", "glx-extract-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := Extract(ctx, p, dir); err != nil {
		return err
	}
	root := os.DirFS(dir + "/squashfs-root")
	return fill(info, root, func(name string) ([]byte, error) { return fs.ReadFile(root, name) })
}

// fill finds the root .desktop file and the icon.
func fill(info *Info, fsys fs.FS, read func(string) ([]byte, error)) error {
	matches, err := fs.Glob(fsys, "*.desktop")
	if err != nil {
		return err
	}
	if len(matches) == 0 {
		return errors.New("no .desktop file at the AppImage root")
	}
	info.DesktopName = matches[0]
	if info.Desktop, err = read(matches[0]); err != nil {
		return err
	}
	info.AppStreamVersion = appStreamVersion(fsys, read)
	candidates := []string{".DirIcon"}
	if df, err := desktop.Parse(info.Desktop); err == nil {
		if icon, ok := df.Get(desktop.MainGroup, "Icon"); ok && icon != "" {
			candidates = append(candidates, icon+".png", icon+".svg")
		}
	}
	for _, c := range candidates {
		if data, err := read(c); err == nil && len(data) > 0 {
			info.Icon = data
			info.IconExt = iconExt(data)
			return nil
		}
	}
	return nil // no icon is not fatal
}

func iconExt(data []byte) string {
	head := strings.TrimSpace(string(data[:min(len(data), 512)]))
	if strings.HasPrefix(head, "<svg") || strings.HasPrefix(head, "<?xml") || strings.Contains(head, "<svg") {
		return "svg"
	}
	return "png"
}

// appStreamVersion returns the first <release version> (AppStream lists
// releases newest first) from usr/share/metainfo or the legacy appdata dir.
func appStreamVersion(fsys fs.FS, read func(string) ([]byte, error)) string {
	for _, pattern := range []string{"usr/share/metainfo/*.xml", "usr/share/appdata/*.xml"} {
		matches, _ := fs.Glob(fsys, pattern)
		for _, m := range matches {
			data, err := read(m)
			if err != nil {
				continue
			}
			var c struct {
				Releases []struct {
					Version string `xml:"version,attr"`
				} `xml:"releases>release"`
			}
			if xml.Unmarshal(data, &c) == nil && len(c.Releases) > 0 && c.Releases[0].Version != "" {
				return c.Releases[0].Version
			}
		}
	}
	return ""
}
