package integrate

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"glx/internal/appimage"
	"glx/internal/desktop"
	"glx/internal/state"
	"glx/internal/testutil"
)

const emdashExec = "env DESKTOPINTEGRATION=1 Emdash --no-sandbox %U"

// env points every glx path into a temp dir and pretends binfmt is registered.
func env(t *testing.T, appsDir string) (state.Paths, *state.State, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "data"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	if appsDir == "" {
		appsDir = filepath.Join(root, "AppImages")
	}
	t.Setenv("GLX_APPS_DIR", appsDir)
	binfmt := filepath.Join(root, "binfmt")
	_ = os.MkdirAll(binfmt, 0o755)
	_ = os.WriteFile(filepath.Join(binfmt, "appimage_type_2"), nil, 0o644)
	old := BinfmtDir
	BinfmtDir = binfmt
	t.Cleanup(func() { BinfmtDir = old })
	p, err := state.PathsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	dl := filepath.Join(root, "Downloads")
	_ = os.MkdirAll(dl, 0o755)
	return p, &state.State{Version: 1, Apps: map[string]*state.App{}}, dl
}

func readDesktop(t *testing.T, path string) *desktop.File {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := desktop.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func get(f *desktop.File, k string) string { v, _ := f.Get(desktop.MainGroup, k); return v }

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{"SSH Pilot": "ssh-pilot", "Emdash": "emdash", "  Foo__Bar 2 ": "foo-bar-2", "Été!": "t"} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestInstall(t *testing.T) {
	p, st, dl := env(t, "")
	src := testutil.BuildAppImage(t, dl, "Emdash-1.2.22.AppImage", testutil.FakeApp{Name: "Emdash", Version: "1.2.22", Exec: emdashExec})
	id, err := Install(context.Background(), p, st, src, Options{})
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(p.AppsDir, "emdash.AppImage")
	if id != "emdash" {
		t.Fatalf("id = %q", id)
	}
	if fi, err := os.Stat(dest); err != nil || fi.Mode().Perm() != 0o755 {
		t.Fatalf("dest: %v %v", fi, err)
	}
	if _, err := os.Stat(src); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("source should be moved, stat err = %v", err)
	}
	dpath := filepath.Join(p.ApplicationsDir, "glx-emdash.desktop")
	f := readDesktop(t, dpath)
	if get(f, "Exec") != dest+" --no-sandbox %U" || get(f, "TryExec") != dest || get(f, "Icon") != "glx-emdash" || get(f, "X-Glx-Id") != "emdash" {
		t.Errorf("desktop:\n%s", f.Bytes())
	}
	if get(f, "X-AppImage-Version") != "1.2.22" {
		t.Errorf("X-AppImage-Version dropped")
	}
	icon := filepath.Join(p.IconsDir, "64x64", "apps", "glx-emdash.png")
	if _, err := os.Stat(icon); err != nil {
		t.Errorf("icon: %v", err)
	}
	a := st.Apps["emdash"]
	if a == nil || a.Version != "1.2.22" || a.Path != dest || a.Desktop != dpath || len(a.Icons) != 1 || a.Icons[0] != icon || a.SHA256 == "" || a.Name != "Emdash" || a.Source != nil {
		t.Fatalf("app = %+v", a)
	}
	if v, err := exec.LookPath("desktop-file-validate"); err == nil {
		if out, err := exec.Command(v, dpath).CombinedOutput(); err != nil {
			t.Errorf("desktop-file-validate: %v\n%s", err, out)
		}
	}
}

func TestInstallKeep(t *testing.T) {
	p, st, dl := env(t, "")
	src := testutil.BuildAppImage(t, dl, "e.AppImage", testutil.FakeApp{Name: "Emdash"})
	if _, err := Install(context.Background(), p, st, src, Options{Keep: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatalf("source should be kept: %v", err)
	}
}

func TestInstallEmbeddedSource(t *testing.T) {
	p, st, dl := env(t, "")
	upd := "gh-releases-zsync|mfat|sshpilot|latest|sshpilot-*-linux-x86_64.AppImage.zsync"
	src := testutil.BuildAppImage(t, dl, "s.AppImage", testutil.FakeApp{Name: "SSH Pilot", UpdateInfo: upd})
	id, err := Install(context.Background(), p, st, src, Options{Keep: true})
	if err != nil || id != "ssh-pilot" {
		t.Fatalf("id=%q err=%v", id, err)
	}
	if s := st.Apps[id].Source; s == nil || s.Origin != "embedded" || s.Repo != "mfat/sshpilot" {
		t.Fatalf("source = %+v", s)
	}
	user := &state.Source{Type: "github", Repo: "me/fork", Release: "latest", Origin: "user"}
	if _, err := Install(context.Background(), p, st, src, Options{Keep: true, Source: user}); err != nil {
		t.Fatal(err)
	}
	if s := st.Apps[id].Source; s == nil || s.Origin != "user" || s.Repo != "me/fork" {
		t.Fatalf("user source = %+v", s)
	}
}

func TestInstallSameAppTwice(t *testing.T) {
	p, st, dl := env(t, "")
	a := testutil.BuildAppImage(t, dl, "a.AppImage", testutil.FakeApp{Name: "Emdash", Version: "1.0.0"})
	if _, err := Install(context.Background(), p, st, a, Options{}); err != nil {
		t.Fatal(err)
	}
	b := testutil.BuildAppImage(t, dl, "b.AppImage", testutil.FakeApp{Name: "Emdash", Version: "2.0.0"})
	if _, err := Install(context.Background(), p, st, b, Options{}); err != nil {
		t.Fatal(err)
	}
	desktops, _ := filepath.Glob(filepath.Join(p.ApplicationsDir, "glx-*.desktop"))
	files, _ := os.ReadDir(p.AppsDir)
	if len(desktops) != 1 || len(st.Apps) != 1 || st.Apps["emdash"].Version != "2.0.0" || len(files) != 1 || files[0].Name() != "emdash.AppImage" {
		t.Fatalf("desktops=%v apps=%v files=%v", desktops, st.Apps, files)
	}
}

func TestInstallPathWithSpaces(t *testing.T) {
	root := t.TempDir()
	p, st, dl := env(t, filepath.Join(root, "My Apps"))
	src := testutil.BuildAppImage(t, dl, "e.AppImage", testutil.FakeApp{Name: "Emdash", Exec: "Emdash %U"})
	if _, err := Install(context.Background(), p, st, src, Options{}); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(p.AppsDir, "emdash.AppImage")
	f := readDesktop(t, filepath.Join(p.ApplicationsDir, "glx-emdash.desktop"))
	if get(f, "Exec") != `"`+dest+`" %U` || get(f, "TryExec") != dest {
		t.Fatalf("Exec=%q TryExec=%q", get(f, "Exec"), get(f, "TryExec"))
	}
}

func TestInstallRejectsNonAppImage(t *testing.T) {
	p, st, dl := env(t, "")
	src := filepath.Join(dl, "notes.AppImage")
	_ = os.WriteFile(src, []byte("just some text, definitely not an ELF"), 0o644)
	if _, err := Install(context.Background(), p, st, src, Options{}); !errors.Is(err, appimage.ErrNotAppImage) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal("source was moved")
	}
	desktops, _ := filepath.Glob(filepath.Join(p.ApplicationsDir, "glx-*"))
	if len(st.Apps) != 0 || len(desktops) != 0 {
		t.Fatal("state or desktop changed")
	}
}

func TestWrapper(t *testing.T) {
	p, st, dl := env(t, "")
	BinfmtDir = t.TempDir() // nothing registered
	bin := t.TempDir()
	_ = os.WriteFile(filepath.Join(bin, "appimage-run"), []byte("#!/bin/sh\n"), 0o755)
	src := testutil.BuildAppImage(t, dl, "e.AppImage", testutil.FakeApp{Name: "Emdash", Exec: "Emdash %U"})
	t.Setenv("PATH", bin) // after building the fixture (needs mksquashfs)
	if _, err := Install(context.Background(), p, st, src, Options{}); err != nil {
		t.Fatal(err)
	}
	f := readDesktop(t, filepath.Join(p.ApplicationsDir, "glx-emdash.desktop"))
	if !strings.HasPrefix(get(f, "Exec"), "appimage-run ") {
		t.Fatalf("Exec = %q", get(f, "Exec"))
	}
}

func TestRemove(t *testing.T) {
	p, st, dl := env(t, "")
	src := testutil.BuildAppImage(t, dl, "e.AppImage", testutil.FakeApp{Name: "Emdash"})
	if _, err := Install(context.Background(), p, st, src, Options{}); err != nil {
		t.Fatal(err)
	}
	a := *st.Apps["emdash"]
	if err := Remove(p, st, "emdash", false); err != nil {
		t.Fatal(err)
	}
	for _, f := range append([]string{a.Path, a.Desktop}, a.Icons...) {
		if _, err := os.Stat(f); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s still exists", f)
		}
	}
	if len(st.Apps) != 0 {
		t.Fatal("registry entry kept")
	}
	if err := Remove(p, st, "emdash", false); err == nil {
		t.Fatal("removing unknown id should fail")
	}

	src = testutil.BuildAppImage(t, dl, "e.AppImage", testutil.FakeApp{Name: "Emdash"})
	_, _ = Install(context.Background(), p, st, src, Options{})
	path := st.Apps["emdash"].Path
	if err := Remove(p, st, "emdash", true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("keepFile: AppImage deleted")
	}
}

func TestResolveID(t *testing.T) {
	info := &appimage.Info{Desktop: []byte("[Desktop Entry]\nName=SSH Pilot\n")}
	if id, name, err := ResolveID(info, "/x/ssh_pilot.appimage", ""); err != nil || id != "ssh-pilot" || name != "SSH Pilot" {
		t.Fatalf("got %q %q %v", id, name, err)
	}
	if id, _, _ := ResolveID(info, "/x/a.AppImage", "custom"); id != "custom" {
		t.Fatalf("override: %q", id)
	}
	if _, _, err := ResolveID(info, "/x/a.AppImage", "Bad Id"); err == nil {
		t.Fatal("invalid override accepted")
	}
	noName := &appimage.Info{Desktop: []byte("[Desktop Entry]\nType=Application\n")}
	if id, name, _ := ResolveID(noName, "/x/My_Tool.AppImage", ""); id != "my-tool" || name != "my-tool" {
		t.Fatalf("from filename: %q %q", id, name)
	}
}

func TestIconDirIsStandardHicolorSize(t *testing.T) {
	cases := map[int]string{1024: "512x512", 512: "512x512", 300: "256x256", 64: "64x64", 50: "48x48", 8: "16x16"}
	for px, dir := range cases {
		p, st, dl := env(t, "")
		src := testutil.BuildAppImage(t, dl, "e.AppImage", testutil.FakeApp{Name: "Emdash", Icon: testutil.PNG(px, px)})
		if _, err := Install(context.Background(), p, st, src, Options{}); err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(p.IconsDir, dir, "apps", "glx-emdash.png")
		if got := st.Apps["emdash"].Icons; len(got) != 1 || got[0] != want {
			t.Errorf("%dpx: icons = %v, want %s", px, got, want)
		}
	}
}

func TestInstallVersionFromAppStream(t *testing.T) {
	meta := `<component><releases><release version="6.6.6"/></releases></component>`
	p, st, dl := env(t, "")
	src := testutil.BuildAppImage(t, dl, "s.AppImage", testutil.FakeApp{Name: "SSH Pilot", Metainfo: meta})
	if _, err := Install(context.Background(), p, st, src, Options{}); err != nil {
		t.Fatal(err)
	}
	if v := st.Apps["ssh-pilot"].Version; v != "6.6.6" {
		t.Fatalf("version = %q, want 6.6.6 from AppStream", v)
	}
	src = testutil.BuildAppImage(t, dl, "e.AppImage", testutil.FakeApp{Name: "Emdash", Version: "1.2.22", Metainfo: meta})
	if _, err := Install(context.Background(), p, st, src, Options{}); err != nil {
		t.Fatal(err)
	}
	if v := st.Apps["emdash"].Version; v != "1.2.22" {
		t.Fatalf("X-AppImage-Version must win, got %q", v)
	}
}
