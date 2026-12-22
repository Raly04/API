package appimage

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"glx/internal/testutil"
)

const sshPilotUpd = "gh-releases-zsync|mfat|sshpilot|latest|sshpilot-*-linux-x86_64.AppImage.zsync"

func TestCheck(t *testing.T) {
	dir := t.TempDir()
	p := testutil.BuildAppImage(t, dir, "e.AppImage", testutil.FakeApp{Name: "Emdash"})
	if typ, err := Check(p); err != nil || typ != 2 {
		t.Fatalf("Check = %d, %v", typ, err)
	}
	txt := filepath.Join(dir, "a.txt")
	_ = os.WriteFile(txt, []byte("hello, this is not an AppImage at all"), 0o644)
	if _, err := Check(txt); !errors.Is(err, ErrNotAppImage) {
		t.Fatalf("text: err = %v", err)
	}
	self, _ := os.ReadFile("/proc/self/exe")
	plain := filepath.Join(dir, "plain")
	_ = os.WriteFile(plain, self, 0o755)
	if _, err := Check(plain); !errors.Is(err, ErrNotAppImage) {
		t.Fatalf("plain ELF: err = %v", err)
	}
}

func TestPayloadOffset(t *testing.T) {
	p := testutil.BuildAppImage(t, t.TempDir(), "e.AppImage", testutil.FakeApp{Name: "Emdash"})
	off, err := PayloadOffset(p)
	if err != nil || off != testutil.ELFSize {
		t.Fatalf("PayloadOffset = %d, %v; want %d", off, err, testutil.ELFSize)
	}
}

func TestUpdateInfo(t *testing.T) {
	dir := t.TempDir()
	p := testutil.BuildAppImage(t, dir, "s.AppImage", testutil.FakeApp{Name: "SSH Pilot", UpdateInfo: sshPilotUpd})
	if u, err := UpdateInfo(p); err != nil || u != sshPilotUpd {
		t.Fatalf("UpdateInfo = %q, %v", u, err)
	}
	q := testutil.BuildAppImage(t, dir, "e.AppImage", testutil.FakeApp{Name: "Emdash"})
	if u, err := UpdateInfo(q); err != nil || u != "" {
		t.Fatalf("UpdateInfo empty = %q, %v", u, err)
	}
}

func TestInspectSquashfs(t *testing.T) {
	icon := testutil.PNG(64, 64)
	p := testutil.BuildAppImage(t, t.TempDir(), "e.AppImage", testutil.FakeApp{Name: "Emdash", Version: "1.2.22", Icon: icon, UpdateInfo: sshPilotUpd})
	info, err := Inspect(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if info.DesktopName != "emdash.desktop" || !strings.Contains(string(info.Desktop), "Name=Emdash") {
		t.Errorf("desktop = %q %q", info.DesktopName, info.Desktop)
	}
	if !bytes.Equal(info.Icon, icon) || info.IconExt != "png" {
		t.Errorf("icon ext=%q len=%d", info.IconExt, len(info.Icon))
	}
	if info.UsedFallback || info.Type != 2 || info.UpdateInfo != sshPilotUpd {
		t.Errorf("info = %+v", info)
	}
}

func TestInspectSVGIcon(t *testing.T) {
	p := testutil.BuildAppImage(t, t.TempDir(), "e.AppImage", testutil.FakeApp{Name: "Emdash", IconExt: "svg"})
	info, err := Inspect(context.Background(), p)
	if err != nil || info.IconExt != "svg" {
		t.Fatalf("info=%+v err=%v", info, err)
	}
}

func TestInspectFallback(t *testing.T) {
	p := testutil.BuildAppImage(t, t.TempDir(), "e.AppImage", testutil.FakeApp{Name: "Emdash", BadPayload: true})
	orig := Extract
	defer func() { Extract = orig }()
	Extract = func(ctx context.Context, appimage, dir string) error {
		root := filepath.Join(dir, "squashfs-root")
		_ = os.MkdirAll(root, 0o755)
		_ = os.WriteFile(filepath.Join(root, "x.desktop"), []byte("[Desktop Entry]\nName=X\nIcon=x\n"), 0o644)
		_ = os.WriteFile(filepath.Join(root, "x.png"), testutil.PNG(8, 8), 0o644)
		return os.Symlink("x.png", filepath.Join(root, ".DirIcon"))
	}
	info, err := Inspect(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if !info.UsedFallback || info.DesktopName != "x.desktop" || info.IconExt != "png" || len(info.Icon) == 0 {
		t.Fatalf("info = %+v", info)
	}
}

// Important #1: the fallback must work for relative paths and files without +x.
func TestExtractRelativeNonExecutable(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\n[ \"$1\" = --appimage-extract ] || exit 3\nmkdir -p squashfs-root && echo '[Desktop Entry]' > squashfs-root/x.desktop\n"
	if err := os.WriteFile(filepath.Join(dir, "Foo.AppImage"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	out := t.TempDir()
	if err := Extract(context.Background(), "Foo.AppImage", out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "squashfs-root", "x.desktop")); err != nil {
		t.Fatal(err)
	}
}

const sshPilotMetainfo = `<?xml version="1.0" encoding="UTF-8"?>
<component type="desktop-application">
  <id>io.github.mfat.sshpilot</id>
  <releases>
    <release version="6.6.6" date="2026-12-22"><description><p>x</p></description></release>
    <release version="6.6.5" date="2026-12-21"/>
  </releases>
</component>`

func TestInspectAppStreamVersion(t *testing.T) {
	dir := t.TempDir()
	p := testutil.BuildAppImage(t, dir, "s.AppImage", testutil.FakeApp{Name: "SSH Pilot", Metainfo: sshPilotMetainfo})
	info, err := Inspect(context.Background(), p)
	if err != nil || info.AppStreamVersion != "6.6.6" {
		t.Fatalf("AppStreamVersion = %q, err %v", info.AppStreamVersion, err)
	}
	q := testutil.BuildAppImage(t, dir, "o.AppImage", testutil.FakeApp{Name: "Old", Metainfo: sshPilotMetainfo, MetainfoPath: "usr/share/appdata/old.appdata.xml"})
	if info, err := Inspect(context.Background(), q); err != nil || info.AppStreamVersion != "6.6.6" {
		t.Fatalf("appdata: %+v %v", info, err)
	}
	r := testutil.BuildAppImage(t, dir, "n.AppImage", testutil.FakeApp{Name: "None"})
	if info, err := Inspect(context.Background(), r); err != nil || info.AppStreamVersion != "" {
		t.Fatalf("none: %+v %v", info, err)
	}
	bad := testutil.BuildAppImage(t, dir, "b.AppImage", testutil.FakeApp{Name: "Bad", Metainfo: "<component><releases"})
	if _, err := Inspect(context.Background(), bad); err != nil {
		t.Fatalf("broken metainfo must not fail Inspect: %v", err)
	}
}
