package selfupdate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	oldStore = "/nix/store/aaaa-glx-0.1.0"
	newStore = "/nix/store/bbbb-glx-0.1.0"
	nixFlag  = "--extra-experimental-features"
)

type call []string

// fake records every command and answers by command prefix.
type fake struct {
	calls   []call
	head    string
	failOn  string // prefix of the joined command that must fail
	addFail string // store path whose `profile add` fails
}

func (f *fake) run(_ context.Context, name string, args ...string) (string, error) {
	c := append(call{name}, args...)
	f.calls = append(f.calls, c)
	joined := strings.Join(c, " ")
	if f.failOn != "" && strings.HasPrefix(joined, f.failOn) {
		return "", errors.New("boom: " + joined)
	}
	switch {
	case name == "git" && len(args) > 2 && args[2] == "rev-parse":
		return f.head, nil
	case name == "nix-build":
		return newStore, nil
	case name == "nix" && f.addFail != "" && args[len(args)-1] == f.addFail && args[len(args)-2] == "add":
		return "", errors.New("add failed")
	}
	return "", nil
}

func opts(t *testing.T, f *fake, commit string) Options {
	return Options{Repo: "https://example.com/r.git", CacheDir: t.TempDir(), Commit: commit,
		Executable: oldStore + "/bin/glx", Run: f.run}
}

func src(o Options) string { return filepath.Join(o.CacheDir, "src") }

func TestStorePath(t *testing.T) {
	if p, err := StorePath(oldStore + "/bin/glx"); err != nil || p != oldStore {
		t.Fatalf("got %q %v", p, err)
	}
	for _, bad := range []string{"/home/u/API/glx", "/nix/store/aaaa-glx-0.1.0/glx", "/tmp/go-build1/exe/glx"} {
		if _, err := StorePath(bad); !errors.Is(err, ErrNotNixProfile) {
			t.Errorf("StorePath(%q) err = %v", bad, err)
		}
	}
}

func TestUpToDate(t *testing.T) {
	f := &fake{head: "abc1234"}
	o := opts(t, f, "abc1234")
	r, err := Run(context.Background(), o)
	if err != nil || r.Updated || r.Old != "abc1234" || r.New != "abc1234" {
		t.Fatalf("r=%+v err=%v", r, err)
	}
	want := []call{
		{"git", "clone", "--depth", "1", "--branch", "main", o.Repo, src(o)},
		{"git", "-C", src(o), "rev-parse", "--short", "HEAD"},
	}
	if !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("calls = %v", f.calls)
	}
}

func TestUpdate(t *testing.T) {
	f := &fake{head: "def5678"}
	o := opts(t, f, "abc1234")
	r, err := Run(context.Background(), o)
	if err != nil || !r.Updated || r.Old != "abc1234" || r.New != "def5678" {
		t.Fatalf("r=%+v err=%v", r, err)
	}
	want := []call{
		{"git", "clone", "--depth", "1", "--branch", "main", o.Repo, src(o)},
		{"git", "-C", src(o), "rev-parse", "--short", "HEAD"},
		{"nix-build", src(o), "--no-out-link", "--argstr", "commit", "def5678"},
		{"nix", nixFlag, "nix-command", "profile", "remove", "glx"},
		{"nix", nixFlag, "nix-command", "profile", "add", newStore},
	}
	if !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("calls =\n%v\nwant\n%v", f.calls, want)
	}
}

func TestRollbackWhenAddFails(t *testing.T) {
	f := &fake{head: "def5678", addFail: newStore}
	o := opts(t, f, "abc1234")
	if _, err := Run(context.Background(), o); err == nil {
		t.Fatal("expected error")
	}
	last := f.calls[len(f.calls)-1]
	if !reflect.DeepEqual(last, call{"nix", nixFlag, "nix-command", "profile", "add", oldStore}) {
		t.Fatalf("last call = %v, want rollback add of old store path", last)
	}
}

func TestBuildFailureTouchesNothing(t *testing.T) {
	f := &fake{head: "def5678", failOn: "nix-build"}
	if _, err := Run(context.Background(), opts(t, f, "abc1234")); err == nil {
		t.Fatal("expected error")
	}
	for _, c := range f.calls {
		if c[0] == "nix" {
			t.Fatalf("profile touched: %v", c)
		}
	}
}

func TestRefusesOutsideStore(t *testing.T) {
	f := &fake{head: "def5678"}
	o := opts(t, f, "abc1234")
	o.Executable = "/home/u/API/glx"
	if _, err := Run(context.Background(), o); !errors.Is(err, ErrNotNixProfile) {
		t.Fatalf("err = %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("commands ran: %v", f.calls)
	}
}

func TestUnknownCommitRebuilds(t *testing.T) {
	f := &fake{head: "unknown"}
	r, err := Run(context.Background(), opts(t, f, "unknown"))
	if err != nil || !r.Updated {
		t.Fatalf("r=%+v err=%v", r, err)
	}
}

func TestStaleCacheRemoved(t *testing.T) {
	f := &fake{head: "abc1234"}
	o := opts(t, f, "abc1234")
	stale := filepath.Join(src(o), "old-file")
	_ = os.MkdirAll(src(o), 0o755)
	_ = os.WriteFile(stale, []byte("x"), 0o644)
	if _, err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("stale cache not removed before clone")
	}
}
