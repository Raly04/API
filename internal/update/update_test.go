package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"glx/internal/integrate"
	"glx/internal/source"
	"glx/internal/state"
	"glx/internal/testutil"
)

type fakeLatester map[string]source.Release // by repo; missing repo → error

func (f fakeLatester) Latest(_ context.Context, src state.Source) (source.Release, error) {
	if r, ok := f[src.Repo]; ok {
		return r, nil
	}
	return source.Release{}, errors.New(src.Repo + ": boom")
}

func setup(t *testing.T) (state.Paths, *state.State, string) {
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
	return p, &state.State{Version: 1, Apps: map[string]*state.App{}}, root
}

// install adds a fixture app with version v and a github source on repo.
func install(t *testing.T, p state.Paths, st *state.State, root, name, v, repo string) string {
	t.Helper()
	f := testutil.BuildAppImage(t, root, name+".AppImage", testutil.FakeApp{Name: name, Version: v, Exec: name + " %U"})
	opt := integrate.Options{}
	if repo != "" {
		opt.Source = &state.Source{Type: "github", Repo: repo, Release: "latest", Origin: "user"}
	}
	id, err := integrate.Install(context.Background(), p, st, f, opt)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func serve(t *testing.T, body []byte) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(body) }))
	t.Cleanup(srv.Close)
	return srv
}

func TestCheck(t *testing.T) {
	p, st, root := setup(t)
	install(t, p, st, root, "Alpha", "1.0.0", "o/alpha")
	install(t, p, st, root, "Beta", "1.1.0", "o/beta")
	install(t, p, st, root, "Gamma", "1.0.0", "")
	l := fakeLatester{"o/alpha": {Version: "1.1.0"}, "o/beta": {Version: "1.1.0"}}
	res := Check(context.Background(), l, st, nil)
	if len(res) != 3 || res[0].ID != "alpha" || res[1].ID != "beta" || res[2].ID != "gamma" {
		t.Fatalf("res = %+v", res)
	}
	if !res[0].Available || res[0].Installed != "1.0.0" || res[0].Latest != "1.1.0" || res[0].Err != nil {
		t.Errorf("alpha = %+v", res[0])
	}
	if res[1].Available || res[1].Err != nil {
		t.Errorf("beta = %+v", res[1])
	}
	if !errors.Is(res[2].Err, ErrNoSource) {
		t.Errorf("gamma = %+v", res[2])
	}
	if r := Check(context.Background(), l, st, []string{"nope"}); len(r) != 1 || r[0].Err == nil {
		t.Errorf("unknown id = %+v", r)
	}
}

func TestCheckReportsErrorsPerApp(t *testing.T) {
	p, st, root := setup(t)
	install(t, p, st, root, "Alpha", "1.0.0", "o/alpha")
	install(t, p, st, root, "Beta", "1.0.0", "o/beta")
	res := Check(context.Background(), fakeLatester{"o/beta": {Version: "2.0.0"}}, st, nil)
	if res[0].Err == nil || res[1].Err != nil || !res[1].Available {
		t.Fatalf("res = %+v", res)
	}
}

func applySetup(t *testing.T) (state.Paths, *state.State, string, []byte, state.App) {
	p, st, root := setup(t)
	install(t, p, st, root, "Alpha", "1.0.0", "o/alpha")
	before, _ := os.ReadFile(st.Apps["alpha"].Path)
	return p, st, root, before, *st.Apps["alpha"]
}

func assertUntouched(t *testing.T, p state.Paths, st *state.State, before []byte, app state.App) {
	t.Helper()
	now, _ := os.ReadFile(app.Path)
	if !bytes.Equal(now, before) {
		t.Error("AppImage changed")
	}
	if st.Apps["alpha"].Version != app.Version || st.Apps["alpha"].SHA256 != app.SHA256 {
		t.Error("registry changed")
	}
	if parts, _ := filepath.Glob(filepath.Join(p.AppsDir, ".*.part")); len(parts) != 0 {
		t.Errorf(".part left: %v", parts)
	}
}

func TestApply(t *testing.T) {
	p, st, root, _, app := applySetup(t)
	v2 := testutil.BuildAppImage(t, t.TempDir(), "x", testutil.FakeApp{Name: "Alpha", Version: "1.1.0", Exec: "Alpha %U"})
	body, _ := os.ReadFile(v2)
	srv := serve(t, body)
	sum := sha256.Sum256(body)
	r := Result{ID: "alpha", Available: true, Release: source.Release{Version: "1.1.0", AssetURL: srv.URL, Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:])}}
	if err := Apply(context.Background(), p, st, srv.Client(), r); err != nil {
		t.Fatal(err)
	}
	now, _ := os.ReadFile(app.Path)
	if !bytes.Equal(now, body) || st.Apps["alpha"].Version != "1.1.0" || st.Apps["alpha"].SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("not updated: %+v", st.Apps["alpha"])
	}
	d, _ := os.ReadFile(st.Apps["alpha"].Desktop)
	if !bytes.Contains(d, []byte("Exec="+app.Path+" %U")) {
		t.Errorf("desktop:\n%s", d)
	}
	if parts, _ := filepath.Glob(filepath.Join(p.AppsDir, ".*.part")); len(parts) != 0 {
		t.Errorf(".part left: %v", parts)
	}
	_ = root
}

func TestApplyRejectsNonAppImage(t *testing.T) {
	p, st, _, before, app := applySetup(t)
	srv := serve(t, []byte("<html><body>Not Found</body></html>"))
	r := Result{ID: "alpha", Release: source.Release{Version: "1.1.0", AssetURL: srv.URL}}
	if err := Apply(context.Background(), p, st, srv.Client(), r); err == nil {
		t.Fatal("expected error")
	}
	assertUntouched(t, p, st, before, app)
}

func TestApplyTruncated(t *testing.T) {
	p, st, _, before, app := applySetup(t)
	v2 := testutil.BuildAppImage(t, t.TempDir(), "x", testutil.FakeApp{Name: "Alpha", Version: "1.1.0"})
	body, _ := os.ReadFile(v2)
	srv := serve(t, body)
	r := Result{ID: "alpha", Release: source.Release{Version: "1.1.0", AssetURL: srv.URL, Size: int64(len(body)) + 100}}
	if err := Apply(context.Background(), p, st, srv.Client(), r); err == nil {
		t.Fatal("expected error")
	}
	assertUntouched(t, p, st, before, app)
}

func TestApplyBadChecksum(t *testing.T) {
	p, st, _, before, app := applySetup(t)
	v2 := testutil.BuildAppImage(t, t.TempDir(), "x", testutil.FakeApp{Name: "Alpha", Version: "1.1.0"})
	body, _ := os.ReadFile(v2)
	srv := serve(t, body)
	r := Result{ID: "alpha", Release: source.Release{Version: "1.1.0", AssetURL: srv.URL, SHA256: "00"}}
	if err := Apply(context.Background(), p, st, srv.Client(), r); err == nil {
		t.Fatal("expected error")
	}
	assertUntouched(t, p, st, before, app)
}

func TestApplyHTTPError(t *testing.T) {
	p, st, _, before, app := applySetup(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "nope", 500) }))
	defer srv.Close()
	r := Result{ID: "alpha", Release: source.Release{Version: "1.1.0", AssetURL: srv.URL}}
	if err := Apply(context.Background(), p, st, srv.Client(), r); err == nil {
		t.Fatal("expected error")
	}
	assertUntouched(t, p, st, before, app)
}
