# glx self-update Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: superpowers:executing-plans. Steps use checkbox (`- [ ]`) syntax.

**Goal:** `glx self-update` rebuilds glx from the GitHub repo and swaps the nix profile entry.
**Architecture:** `internal/selfupdate` drives git/nix through an injectable command runner; `cmd/glx` wires it and embeds the commit via ldflags.
**Tech Stack:** Go stdlib, git, nix-build, nix profile.
**Spec:** `docs/superpowers/specs/2026-12-22-glx-self-update-design.md`

## Global Constraints
- Every `nix` call (not `nix-build`) gets `--extra-experimental-features nix-command`.
- Default repo `https://github.com/Raly04/API.git`, branch `main`, cache `$XDG_CACHE_HOME/glx/src`.
- Tests never run real git/nix: the runner is faked.

## Review Focus
1. `nix profile add` fails after `remove` → old store path re-added, error returned. *(Task 1: `TestRollbackWhenAddFails`)*
2. Build fails → no `nix profile` command runs. *(Task 1: `TestBuildFailureTouchesNothing`)*
3. glx run from outside `/nix/store` (dev build) → clear error, no clone. *(Task 1: `TestRefusesOutsideStore`)*
4. Commit unknown (`unknown`) → always rebuild. *(Task 1: `TestUnknownCommitRebuilds`)*
5. Stale cache dir from a previous run → removed before clone. *(Task 1: `TestStaleCacheRemoved`)*

---

### Task 1: selfupdate package

**Files:** Create `internal/selfupdate/selfupdate.go`, test `internal/selfupdate/selfupdate_test.go`.

**Interfaces — Produces:**
- `type Runner func(ctx context.Context, name string, args ...string) (string, error)` — returns trimmed stdout; error includes stderr.
- `type Options struct { Repo, CacheDir, Commit, Executable string; Run Runner }` — `Executable` = resolved path of the running binary.
- `type Result struct { Old, New string; Updated bool }`
- `func StorePath(executable string) (string, error)` — `/nix/store/<hash>-glx-<v>/bin/glx` → `/nix/store/<hash>-glx-<v>`; else `ErrNotNixProfile`.
- `func Run(ctx context.Context, o Options) (Result, error)`

Command sequence (exact): `git clone --depth 1 --branch main <Repo> <CacheDir>/src`; `git -C <src> rev-parse --short HEAD`; `nix-build <src> --no-out-link --argstr commit <head>`; `nix --extra-experimental-features nix-command profile remove glx`; `nix --extra-experimental-features nix-command profile add <new>`; on add failure `nix … profile add <old>`.

- [ ] Write tests: `TestStorePath`, `TestUpToDate` (head == Commit → only clone + rev-parse ran, Updated false), `TestUpdate` (exact 5-command sequence, Result{Old,New,true}), the five Review Focus tests.
- [ ] Run `nix-shell --run 'go test ./internal/selfupdate/'` — FAIL (undefined).
- [ ] Implement.
- [ ] Run — PASS. Commit `feat: selfupdate package`.

### Task 2: CLI wiring and build metadata

**Files:** Modify `cmd/glx/main.go`, `cmd/glx/commands.go`, `cmd/glx/main_test.go`, `default.nix`, `README.md`.

- `var commit = "unknown"`; `glx version` → `glx <version> (<commit>)`.
- `var runSelfUpdate = selfupdate.Run` (replaceable in tests); `self-update [--repo URL]`; repo from flag, `GLX_REPO`, default.
- `default.nix`: `{ pkgs ? import <nixpkgs> { }, commit ? "unknown" }`, ldflags add `"-X main.commit=${commit}"`.

- [ ] Write tests: `TestVersionShowsCommit`, `TestSelfUpdateRepoPrecedence` (flag > GLX_REPO > default, via fake runSelfUpdate capturing Options), `TestSelfUpdateUpToDateMessage`.
- [ ] Run — FAIL. Implement. Run full suite + lint — PASS.
- [ ] `nix-build --argstr commit test && ./result/bin/glx version` → `glx 0.1.0 (test)`.
- [ ] Commit `feat: glx self-update`.
