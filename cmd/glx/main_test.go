package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"glx/internal/integrate"
	"glx/internal/selfupdate"
	"glx/internal/source"
	"glx/internal/state"
	"glx/internal/testutil"
	"glx/internal/update"
)

type fakeLatester map[string]source.Release

func (f fakeLatester) Latest(_ context.Context, src state.Source) (source.Release, error) {
	return f[src.Repo], nil
}

func setup(t *testing.T) (root string) {
	t.Helper()
	root = t.TempDir()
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
	return root
}

func glx(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(args, strings.NewReader(stdin), &out, &errb)
	return code, out.String(), errb.String()
}

func fixture(t *testing.T, root, name, version string) string {
	return testutil.BuildAppImage(t, root, strings.ToLower(name)+"-"+version+".AppImage", testutil.FakeApp{Name: name, Version: version, Exec: name + " %U"})
}

func TestUsage(t *testing.T) {
	setup(t)
	if c, _, _ := glx(t, ""); c != 2 {
		t.Errorf("no args: %d", c)
	}
	if c, _, e := glx(t, "", "frobnicate"); c != 2 || !strings.Contains(e, "frobnicate") {
		t.Errorf("unknown: %d %q", c, e)
	}
	if c, out, _ := glx(t, "", "version"); c != 0 || !strings.HasPrefix(out, "glx ") {
		t.Errorf("version: %d %q", c, out)
	}
	if c, _, _ := glx(t, "", "add"); c != 2 {
		t.Errorf("add without file: %d", c)
	}
}

func TestAddListInfoRemove(t *testing.T) {
	root := setup(t)
	f := fixture(t, root, "Emdash", "1.2.22")
	if c, out, e := glx(t, "", "add", f); c != 0 || !strings.Contains(out, "emdash") {
		t.Fatalf("add: %d %q %q", c, out, e)
	}
	c, out, _ := glx(t, "", "list")
	if c != 0 || !strings.Contains(out, "emdash") || !strings.Contains(out, "1.2.22") || !strings.Contains(out, "ID") {
		t.Fatalf("list: %d %q", c, out)
	}
	_, out, _ = glx(t, "", "list", "--json")
	var apps map[string]state.App
	if err := json.Unmarshal([]byte(out), &apps); err != nil || apps["emdash"].Version != "1.2.22" {
		t.Fatalf("list --json: %v %q", err, out)
	}
	_, out, _ = glx(t, "", "info", "emdash")
	if !strings.Contains(out, filepath.Join(root, "AppImages", "emdash.AppImage")) {
		t.Fatalf("info: %q", out)
	}
	if c, _, _ := glx(t, "", "info", "nope"); c != 1 {
		t.Fatalf("info unknown: %d", c)
	}
	if c, _, _ := glx(t, "n\n", "remove", "emdash"); c != 1 {
		t.Fatalf("remove declined: %d", c)
	}
	if c, _, e := glx(t, "", "remove", "emdash", "--yes"); c != 0 {
		t.Fatalf("remove: %d %q", c, e)
	}
	_, out, _ = glx(t, "", "list")
	if strings.Contains(out, "emdash") {
		t.Fatalf("still listed: %q", out)
	}
}

func TestAddReplacePrompt(t *testing.T) {
	root := setup(t)
	glx(t, "", "add", fixture(t, root, "Emdash", "1.0.0"))
	f2 := fixture(t, root, "Emdash", "2.0.0")
	if c, _, _ := glx(t, "n\n", "add", f2); c != 1 {
		t.Fatalf("declined replace: %d", c)
	}
	if _, err := os.Stat(f2); err != nil {
		t.Fatal("declined replace moved the file")
	}
	_, out, _ := glx(t, "", "list")
	if !strings.Contains(out, "1.0.0") {
		t.Fatalf("declined replace changed state: %q", out)
	}
	if c, _, e := glx(t, "", "add", f2, "--yes"); c != 0 {
		t.Fatalf("replace: %d %q", c, e)
	}
	_, out, _ = glx(t, "", "list")
	if !strings.Contains(out, "2.0.0") {
		t.Fatalf("not replaced: %q", out)
	}
}

func TestSourceSetClear(t *testing.T) {
	root := setup(t)
	glx(t, "", "add", fixture(t, root, "Emdash", "1.0.0"))
	if c, _, e := glx(t, "", "source", "emdash", "github:o/emdash"); c != 0 {
		t.Fatalf("source: %d %q", c, e)
	}
	_, out, _ := glx(t, "", "list")
	if !strings.Contains(out, "o/emdash") {
		t.Fatalf("list: %q", out)
	}
	if c, _, _ := glx(t, "", "source", "emdash", "nonsense"); c != 1 {
		t.Fatalf("bad spec: %d", c)
	}
	glx(t, "", "source", "emdash", "--clear")
	_, out, _ = glx(t, "", "list")
	if strings.Contains(out, "o/emdash") {
		t.Fatalf("not cleared: %q", out)
	}
}

func TestCheckAndUpdate(t *testing.T) {
	root := setup(t)
	glx(t, "", "add", fixture(t, root, "Emdash", "1.0.0"), "--source", "github:o/emdash")
	glx(t, "", "add", fixture(t, root, "Other", "1.0.0"))
	v2, _ := os.ReadFile(fixture(t, t.TempDir(), "Emdash", "1.1.0"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(v2) }))
	defer srv.Close()
	oldL, oldC := newLatester, httpClient
	newLatester = func() update.Latester {
		return fakeLatester{"o/emdash": {Tag: "v1.1.0", Version: "1.1.0", AssetURL: srv.URL, Size: int64(len(v2))}}
	}
	httpClient = srv.Client()
	t.Cleanup(func() { newLatester, httpClient = oldL, oldC })

	c, out, _ := glx(t, "", "check")
	if c != 0 || !strings.Contains(out, "1.0.0 → 1.1.0") || !strings.Contains(out, "pas de source") {
		t.Fatalf("check: %d %q", c, out)
	}
	if c, _, _ := glx(t, "", "update"); c != 2 {
		t.Fatalf("update without args: %d", c)
	}
	if c, _, e := glx(t, "", "update", "--all", "--yes"); c != 0 {
		t.Fatalf("update: %d %q", c, e)
	}
	_, out, _ = glx(t, "", "list")
	if !strings.Contains(out, "1.1.0") {
		t.Fatalf("not updated: %q", out)
	}
	_, out, _ = glx(t, "", "check", "emdash")
	if !strings.Contains(out, "à jour") {
		t.Fatalf("check after update: %q", out)
	}
}

func TestDoctorDryRunChangesNothing(t *testing.T) {
	root := setup(t)
	apps := filepath.Join(root, "AppImages")
	_ = os.MkdirAll(apps, 0o755)
	testutil.BuildAppImage(t, apps, "emdash.appimage", testutil.FakeApp{Name: "Emdash"})
	c, out, _ := glx(t, "", "doctor")
	if c != 0 || !strings.Contains(out, "emdash.appimage") {
		t.Fatalf("doctor: %d %q", c, out)
	}
	if _, err := os.Stat(filepath.Join(apps, "emdash.appimage")); err != nil {
		t.Fatal("dry run moved the file")
	}
	if c, _, e := glx(t, "", "doctor", "--fix", "--yes"); c != 0 {
		t.Fatalf("doctor --fix: %d %q", c, e)
	}
	_, out, _ = glx(t, "", "list")
	if !strings.Contains(out, "emdash") {
		t.Fatalf("not adopted: %q", out)
	}
	_, out, _ = glx(t, "", "doctor")
	if !strings.Contains(out, "Aucun problème") {
		t.Fatalf("doctor after fix: %q", out)
	}
}

func TestFlagsAfterArgs(t *testing.T) {
	root := setup(t)
	f := fixture(t, root, "Emdash", "1.0.0")
	if c, _, e := glx(t, "", "add", f, "--keep"); c != 0 {
		t.Fatalf("add: %d %q", c, e)
	}
	if _, err := os.Stat(f); err != nil {
		t.Fatal("--keep after positional ignored")
	}
}

func TestVersionShowsCommit(t *testing.T) {
	old := commit
	commit = "abc1234"
	t.Cleanup(func() { commit = old })
	if _, out, _ := glx(t, "", "version"); !strings.Contains(out, "(abc1234)") {
		t.Fatalf("version = %q", out)
	}
}

func fakeSelfUpdate(t *testing.T, res selfupdate.Result) *selfupdate.Options {
	var got selfupdate.Options
	old := runSelfUpdate
	runSelfUpdate = func(_ context.Context, o selfupdate.Options) (selfupdate.Result, error) {
		got = o
		return res, nil
	}
	t.Cleanup(func() { runSelfUpdate = old })
	return &got
}

func TestSelfUpdateRepoPrecedence(t *testing.T) {
	root := setup(t)
	got := fakeSelfUpdate(t, selfupdate.Result{})
	t.Setenv("GLX_REPO", "")
	glx(t, "", "self-update")
	if got.Repo != "https://github.com/Raly04/API.git" || got.CacheDir != filepath.Join(root, "cache", "glx") || got.Run == nil {
		t.Fatalf("default: %+v", got)
	}
	t.Setenv("GLX_REPO", "https://env/r.git")
	glx(t, "", "self-update")
	if got.Repo != "https://env/r.git" {
		t.Fatalf("env: %q", got.Repo)
	}
	glx(t, "", "self-update", "--repo", "https://flag/r.git")
	if got.Repo != "https://flag/r.git" {
		t.Fatalf("flag: %q", got.Repo)
	}
}

func TestSelfUpdateMessages(t *testing.T) {
	setup(t)
	fakeSelfUpdate(t, selfupdate.Result{Old: "abc1234", New: "abc1234"})
	if c, out, _ := glx(t, "", "self-update"); c != 0 || !strings.Contains(out, "déjà à jour (abc1234)") {
		t.Fatalf("up to date: %d %q", c, out)
	}
	fakeSelfUpdate(t, selfupdate.Result{Old: "abc1234", New: "def5678", Updated: true})
	if c, out, _ := glx(t, "", "self-update"); c != 0 || !strings.Contains(out, "abc1234 → def5678") {
		t.Fatalf("updated: %d %q", c, out)
	}
}
