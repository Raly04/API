// Package testutil builds synthetic AppImages for tests.
package testutil

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// FakeApp describes a synthetic AppImage.
type FakeApp struct {
	Name, Version, Exec, UpdateInfo string
	Icon                            []byte // default: 64x64 PNG
	IconExt                         string // "png" (default) or "svg"
	Type                            int    // 2 (default) or 1
	BadPayload                      bool   // random bytes instead of squashfs
	Metainfo                        string // AppStream XML, written to MetainfoPath
	MetainfoPath                    string // default usr/share/metainfo/<slug>.metainfo.xml
}

// PNG returns a valid w×h PNG image.
func PNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// Slug is a minimal slug used for file names inside the fixture.
func Slug(name string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(name), " ", "-"))
}

// ELFSize is the size of the ELF part written by BuildAppImage (payload offset).
const ELFSize = 1112 + 3*64

// BuildAppImage writes a synthetic AppImage at dir/filename and returns its path.
func BuildAppImage(t *testing.T, dir, filename string, a FakeApp) string {
	t.Helper()
	if a.Type == 0 {
		a.Type = 2
	}
	if a.IconExt == "" {
		a.IconExt = "png"
	}
	if a.Icon == nil {
		if a.IconExt == "svg" {
			a.Icon = []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"/>`)
		} else {
			a.Icon = PNG(64, 64)
		}
	}
	if a.Exec == "" {
		a.Exec = "AppRun %U"
	}
	var payload []byte
	if a.BadPayload || a.Type == 1 {
		payload = make([]byte, 4096)
		_, _ = rand.Read(payload)
	} else {
		payload = squashfs(t, a)
	}
	path := filepath.Join(dir, filename)
	var b bytes.Buffer
	b.Write(elf(a))
	b.Write(payload)
	if err := os.WriteFile(path, b.Bytes(), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func squashfs(t *testing.T, a FakeApp) []byte {
	t.Helper()
	if _, err := exec.LookPath("mksquashfs"); err != nil {
		t.Skip("mksquashfs not in PATH (run inside nix-shell)")
	}
	tmp := t.TempDir()
	root := filepath.Join(tmp, "root")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	slug := Slug(a.Name)
	desktop := "[Desktop Entry]\nType=Application\nName=" + a.Name + "\nExec=" + a.Exec +
		"\nIcon=" + slug + "\nX-AppImage-Version=" + a.Version + "\n"
	must(t, os.WriteFile(filepath.Join(root, slug+".desktop"), []byte(desktop), 0o644))
	must(t, os.WriteFile(filepath.Join(root, slug+"."+a.IconExt), a.Icon, 0o644))
	must(t, os.Symlink(slug+"."+a.IconExt, filepath.Join(root, ".DirIcon")))
	must(t, os.WriteFile(filepath.Join(root, "AppRun"), []byte("#!/bin/sh\n"), 0o755))
	if a.Metainfo != "" {
		mp := a.MetainfoPath
		if mp == "" {
			mp = "usr/share/metainfo/" + slug + ".metainfo.xml"
		}
		must(t, os.MkdirAll(filepath.Join(root, filepath.Dir(mp)), 0o755))
		must(t, os.WriteFile(filepath.Join(root, mp), []byte(a.Metainfo), 0o644))
	}
	out := filepath.Join(tmp, "out.sqfs")
	if msg, err := exec.Command("mksquashfs", root, out, "-noappend", "-quiet").CombinedOutput(); err != nil {
		t.Fatalf("mksquashfs: %v: %s", err, msg)
	}
	data, err := os.ReadFile(out)
	must(t, err)
	return data
}

// elf builds a minimal ELF64 LE with sections .shstrtab and .upd_info,
// section headers last, and the AppImage magic at bytes 8..10.
func elf(a FakeApp) []byte {
	const shoff = 1112
	buf := make([]byte, ELFSize)
	copy(buf, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1, 0, 'A', 'I', byte(a.Type)})
	le := binary.LittleEndian
	le.PutUint16(buf[16:], 2)  // ET_EXEC
	le.PutUint16(buf[18:], 62) // x86-64
	le.PutUint32(buf[20:], 1)
	le.PutUint64(buf[40:], shoff)
	le.PutUint16(buf[52:], 64)
	le.PutUint16(buf[54:], 56)
	le.PutUint16(buf[58:], 64)
	le.PutUint16(buf[60:], 3)
	le.PutUint16(buf[62:], 1)
	strtab := "\x00.shstrtab\x00.upd_info\x00"
	copy(buf[64:], strtab)
	updOff := 64 + len(strtab)
	copy(buf[updOff:], a.UpdateInfo)
	sh := func(i int, name, typ uint32, off, size uint64) {
		p := buf[shoff+i*64:]
		le.PutUint32(p[0:], name)
		le.PutUint32(p[4:], typ)
		le.PutUint64(p[24:], off)
		le.PutUint64(p[32:], size)
		le.PutUint64(p[48:], 1)
	}
	sh(1, 1, 3, 64, uint64(len(strtab)))
	sh(2, 11, 1, uint64(updOff), 1024)
	return buf
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
