package doctor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"glx/internal/appimage"
	"glx/internal/integrate"
	"glx/internal/state"
	"glx/internal/testutil"
)

const sshPilotUpd = "gh-releases-zsync|mfat|sshpilot|latest|sshpilot-*-linux-x86_64.AppImage.zsync"

func setup(t *testing.T) (state.Paths, *state.State) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "data"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	t.Setenv("GLX_APPS_DIR", filepath.Join(root, "AppImages"))
	bf := filepath.Join(root, "binfmt")
	_ = os.MkdirAll(bf, 0o755)
	_ = os.WriteFile(filepath.Join(bf, "appimage_type_2"), nil, 0o644)
	old := integrate.BinfmtDir
	integrate.BinfmtDir = bf
	t.Cleanup(func() { integrate.BinfmtDir = old })
	p, _ := state.PathsFromEnv()
	for _, d := range []string{p.AppsDir, p.ApplicationsDir, filepath.Join(p.AppsDir, ".icons")} {
		_ = os.MkdirAll(d, 0o755)
	}
	return p, &state.State{Version: 1, Apps: map[string]*state.App{}}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// gearLeverMess reproduces the state found on the user's machine.
func gearLeverMess(t *testing.T, p state.Paths) {
	testutil.BuildAppImage(t, p.AppsDir, "emdash.appimage", testutil.FakeApp{Name: "Emdash", Version: "1.2.22", Exec: "Emdash --no-sandbox %U"})
	testutil.BuildAppImage(t, p.AppsDir, "ssh_pilot.appimage", testutil.FakeApp{Name: "SSH Pilot", UpdateInfo: sshPilotUpd, Exec: "io.github.mfat.sshpilot"})
	icons := filepath.Join(p.AppsDir, ".icons")
	for _, n := range []string{"emdash", "emdash.appimage_1", "emdash.appimage_2", "emdash.appimage_1_2_22"} {
		write(t, filepath.Join(p.ApplicationsDir, n+".desktop"), "[Desktop Entry]\nName=Emdash\nIcon="+filepath.Join(icons, n)+
			"\nExec=env DESKTOPINTEGRATION=1 Emdash --no-sandbox %U\nX-AppImage-Name=Emdash\n")
		write(t, filepath.Join(icons, n), "png")
	}
	write(t, filepath.Join(p.ApplicationsDir, "ssh_pilot.desktop"), "[Desktop Entry]\nName=SSH Pilot\nIcon="+filepath.Join(icons, "ssh_pilot")+
		"\nExec=env DESKTOPINTEGRATION=1 io.github.mfat.sshpilot\nX-AppImage-Name=SSH Pilot\n")
	write(t, filepath.Join(icons, "ssh_pilot"), "svg")
	write(t, filepath.Join(p.ApplicationsDir, "firefox.desktop"), "[Desktop Entry]\nName=Firefox\nExec=firefox %u\n")
}

func count(issues []Issue, k Kind) int {
	n := 0
	for _, i := range issues {
		if i.Kind == k {
			n++
		}
	}
	return n
}

func yes(string, []string) bool { return true }
func no(string, []string) bool  { return false }

func TestDoctorGearLeverMess(t *testing.T) {
	p, st := setup(t)
	gearLeverMess(t, p)
	issues, err := Scan(p, st)
	if err != nil {
		t.Fatal(err)
	}
	if count(issues, Unmanaged) != 2 || count(issues, Foreign) != 5 || len(issues) != 7 {
		t.Fatalf("issues = %+v", issues)
	}
	var asked []string
	confirm := func(prompt string, files []string) bool { asked = append(asked, files...); return true }
	if err := Fix(context.Background(), p, st, issues, confirm); err != nil {
		t.Fatal(err)
	}
	if len(st.Apps) != 2 || st.Apps["emdash"] == nil || st.Apps["ssh-pilot"] == nil {
		t.Fatalf("apps = %v", st.Apps)
	}
	if s := st.Apps["ssh-pilot"].Source; s == nil || s.Repo != "mfat/sshpilot" {
		t.Fatalf("ssh-pilot source = %+v", s)
	}
	entries, _ := os.ReadDir(p.ApplicationsDir)
	var names []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".desktop") { // ignore mimeinfo.cache
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	if strings.Join(names, ",") != "firefox.desktop,glx-emdash.desktop,glx-ssh-pilot.desktop" {
		t.Fatalf("applications = %v", names)
	}
	if _, err := os.Stat(filepath.Join(p.AppsDir, ".icons")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".icons still there: %v", err)
	}
	if len(asked) != 10 { // 5 desktops + 5 icons
		t.Errorf("confirmed files = %v", asked)
	}
	again, _ := Scan(p, st)
	if len(again) != 0 {
		t.Fatalf("second scan = %+v", again)
	}
}

func TestFixDeclined(t *testing.T) {
	p, st := setup(t)
	gearLeverMess(t, p)
	issues, _ := Scan(p, st)
	if err := Fix(context.Background(), p, st, issues, no); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"emdash.desktop", "emdash.appimage_1.desktop", "ssh_pilot.desktop"} {
		if _, err := os.Stat(filepath.Join(p.ApplicationsDir, n)); err != nil {
			t.Errorf("%s deleted despite refusal", n)
		}
	}
}

func TestScanBrokenDesktop(t *testing.T) {
	p, st := setup(t)
	f := testutil.BuildAppImage(t, t.TempDir(), "e.AppImage", testutil.FakeApp{Name: "Emdash", Exec: "Emdash %U"})
	if _, err := integrate.Install(context.Background(), p, st, f, integrate.Options{}); err != nil {
		t.Fatal(err)
	}
	d := st.Apps["emdash"].Desktop
	write(t, d, "[Desktop Entry]\nName=Emdash\nExec=env DESKTOPINTEGRATION=1 Emdash %U\n")
	issues, _ := Scan(p, st)
	if len(issues) != 1 || issues[0].Kind != BrokenDesktop || issues[0].ID != "emdash" {
		t.Fatalf("issues = %+v", issues)
	}
	if err := Fix(context.Background(), p, st, issues, yes); err != nil {
		t.Fatal(err)
	}
	if again, _ := Scan(p, st); len(again) != 0 {
		t.Fatalf("after fix = %+v", again)
	}
	_ = os.Remove(d)
	if issues, _ := Scan(p, st); len(issues) != 1 || issues[0].Kind != BrokenDesktop {
		t.Fatalf("missing desktop: %+v", issues)
	}
}

func TestScanMissingFile(t *testing.T) {
	p, st := setup(t)
	f := testutil.BuildAppImage(t, t.TempDir(), "e.AppImage", testutil.FakeApp{Name: "Emdash"})
	if _, err := integrate.Install(context.Background(), p, st, f, integrate.Options{}); err != nil {
		t.Fatal(err)
	}
	desk := st.Apps["emdash"].Desktop
	_ = os.Remove(st.Apps["emdash"].Path)
	issues, _ := Scan(p, st)
	if len(issues) != 1 || issues[0].Kind != MissingFile {
		t.Fatalf("issues = %+v", issues)
	}
	if err := Fix(context.Background(), p, st, issues, yes); err != nil {
		t.Fatal(err)
	}
	if len(st.Apps) != 0 {
		t.Fatal("entry kept")
	}
	if _, err := os.Stat(desk); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("desktop kept")
	}
}

// Important #3: adopting a leftover must never overwrite an app glx manages.
func TestFixDoesNotOverwriteManagedApp(t *testing.T) {
	p, st := setup(t)
	f := testutil.BuildAppImage(t, t.TempDir(), "e.AppImage", testutil.FakeApp{Name: "Emdash", Version: "2.0.0"})
	if _, err := integrate.Install(context.Background(), p, st, f, integrate.Options{}); err != nil {
		t.Fatal(err)
	}
	managed, _ := os.ReadFile(st.Apps["emdash"].Path)
	old := testutil.BuildAppImage(t, p.AppsDir, "Emdash-1.0.AppImage", testutil.FakeApp{Name: "Emdash", Version: "1.0.0"})
	issues, _ := Scan(p, st)
	if err := Fix(context.Background(), p, st, issues, yes); err == nil || !strings.Contains(err.Error(), old) {
		t.Fatalf("expected an error naming the duplicate, got %v", err)
	}
	now, _ := os.ReadFile(st.Apps["emdash"].Path)
	if string(now) != string(managed) || st.Apps["emdash"].Version != "2.0.0" {
		t.Fatal("managed app was overwritten")
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal("duplicate file should be left in place")
	}
}

// Important #4: never delete other tools' menu entries if an adoption failed.
func TestFixKeepsForeignEntriesWhenAdoptionFails(t *testing.T) {
	p, st := setup(t)
	gearLeverMess(t, p)
	orig := appimageExtractFails(t)
	defer orig()
	// emdash.appimage becomes unreadable: valid magic, garbage payload, fallback fails.
	testutil.BuildAppImage(t, p.AppsDir, "emdash.appimage", testutil.FakeApp{Name: "Emdash", BadPayload: true})
	issues, _ := Scan(p, st)
	err := Fix(context.Background(), p, st, issues, yes)
	if err == nil {
		t.Fatal("expected adoption error")
	}
	if _, err := os.Stat(filepath.Join(p.ApplicationsDir, "emdash.desktop")); err != nil {
		t.Fatal("foreign entry deleted although adoption failed")
	}
}

func appimageExtractFails(t *testing.T) func() {
	orig := appimage.Extract
	appimage.Extract = func(context.Context, string, string) error { return errors.New("extract failed") }
	return func() { appimage.Extract = orig }
}
