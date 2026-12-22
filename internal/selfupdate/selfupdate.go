// Package selfupdate rebuilds glx from its git repository and swaps the
// nix profile entry (the store is read-only, so the binary cannot replace itself).
package selfupdate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// ErrNotNixProfile is returned when glx does not run from the nix store.
var ErrNotNixProfile = errors.New("glx is not installed through nix profile")

// Runner runs a command and returns its trimmed stdout.
type Runner func(ctx context.Context, name string, args ...string) (string, error)

// Options configure Run.
type Options struct {
	Repo       string // git URL
	CacheDir   string // the clone goes to CacheDir/src
	Commit     string // commit the running binary was built from ("unknown" if not set)
	Executable string // resolved path of the running binary
	Run        Runner
}

// Result describes what Run did.
type Result struct {
	Old, New string
	Updated  bool
}

var storeBin = regexp.MustCompile(`^(/nix/store/[^/]+-glx-[^/]+)/bin/glx$`)

// StorePath returns the store path that contains executable.
func StorePath(executable string) (string, error) {
	m := storeBin.FindStringSubmatch(executable)
	if m == nil {
		return "", fmt.Errorf("%w (running %s)", ErrNotNixProfile, executable)
	}
	return m[1], nil
}

// Exec is the real Runner.
func Exec(ctx context.Context, name string, args ...string) (string, error) {
	var out, errb bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

func nixProfile(args ...string) []string {
	return append([]string{"--extra-experimental-features", "nix-command", "profile"}, args...)
}

// Run clones Repo, and when its HEAD differs from Commit, builds it and
// replaces the glx entry of the user's nix profile (rolling back on failure).
func Run(ctx context.Context, o Options) (Result, error) {
	old, err := StorePath(o.Executable)
	if err != nil {
		return Result{}, err
	}
	src := filepath.Join(o.CacheDir, "src")
	if err := os.RemoveAll(src); err != nil {
		return Result{}, err
	}
	if err := os.MkdirAll(o.CacheDir, 0o755); err != nil {
		return Result{}, err
	}
	if _, err := o.Run(ctx, "git", "clone", "--depth", "1", "--branch", "main", o.Repo, src); err != nil {
		return Result{}, err
	}
	head, err := o.Run(ctx, "git", "-C", src, "rev-parse", "--short", "HEAD")
	if err != nil {
		return Result{}, err
	}
	res := Result{Old: o.Commit, New: head}
	if head == o.Commit && o.Commit != "unknown" && o.Commit != "" {
		return res, nil
	}
	built, err := o.Run(ctx, "nix-build", src, "--no-out-link", "--argstr", "commit", head)
	if err != nil {
		return res, err
	}
	if lines := strings.Split(built, "\n"); len(lines) > 0 {
		built = strings.TrimSpace(lines[len(lines)-1])
	}
	if _, err := o.Run(ctx, "nix", nixProfile("remove", "glx")...); err != nil {
		return res, err
	}
	if _, err := o.Run(ctx, "nix", nixProfile("add", built)...); err != nil {
		if _, rerr := o.Run(ctx, "nix", nixProfile("add", old)...); rerr != nil {
			return res, fmt.Errorf("%w; rollback to %s also failed: %v", err, old, rerr)
		}
		return res, fmt.Errorf("%w; previous glx restored", err)
	}
	res.Updated = true
	return res, nil
}
