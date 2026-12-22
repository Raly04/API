# glx Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build `glx`, a reliable command-line AppImage manager (add / list / info / remove / source / check / update / doctor) that replaces Gear Lever.

**Architecture:** A JSON registry owned by glx is the single source of truth. AppImages are read without being executed (ELF header → squashfs payload), with an `--appimage-extract` fallback. `.desktop` files are regenerated from the embedded one with every `Exec` rewritten to the installed path. Updates come from GitHub releases (full download, atomic replace).

**Tech Stack:** Go 1.27 (CGO off), stdlib `flag` for the CLI, `github.com/CalebQ42/squashfs`, `golang.org/x/mod/semver`. Nix: `shell.nix` (dev), `default.nix` (package).

**Spec:** `docs/superpowers/specs/2026-12-22-glx-appimage-manager-design.md`

## Global Constraints

- Module path `glx`; binary `cmd/glx`; packages under `internal/`.
- Every command runs inside the dev shell: `nix-shell --run '<cmd>'`.
- No cgo. Only these third-party deps: `github.com/CalebQ42/squashfs`, `golang.org/x/mod`.
- Paths: AppImages `~/AppImages/<id>.AppImage` (override `GLX_APPS_DIR`); desktop `$XDG_DATA_HOME/applications/glx-<id>.desktop`; icons `$XDG_DATA_HOME/icons/hicolor/<size>/apps/glx-<id>.<png|svg>` (`scalable` for svg, PNG real size, default `256x256`); registry `$XDG_DATA_HOME/glx/state.json`; cache `$XDG_CACHE_HOME/glx/`. `XDG_DATA_HOME` defaults to `~/.local/share`, `XDG_CACHE_HOME` to `~/.cache`.
- `id` = lowercase slug `[a-z0-9-]` of the embedded `Name=`, else of the file name without extension; `--id` overrides.
- Added key in generated `.desktop`: `X-Glx-Id=<id>`; `Icon=glx-<id>`; `TryExec=<appimage path>`.
- Exit codes: 0 ok, 1 error, 2 usage. `check` returns 0 even when updates exist.
- Tests never touch the real `$HOME`: every test sets `HOME`, `XDG_DATA_HOME`, `XDG_CACHE_HOME`, `GLX_APPS_DIR` to `t.TempDir()` subpaths (`t.Setenv`).
- No network in tests: GitHub is an `httptest.Server`.
- Commit after each task, message prefix `feat:`/`test:`/`chore:`, ending with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

## Review Focus

1. **AppImage path containing spaces or `"$\``** → `Exec`/`TryExec` quoted per Desktop Entry spec; the entry still launches. *(Task 1: `TestQuoteArg`, Task 5: `TestInstallPathWithSpaces`)*
2. **Download returns an HTML error page or is truncated** → rejected before replace; old AppImage, `.desktop` and registry untouched; `.part` removed. *(Task 6: `TestApplyRejectsNonAppImage`, `TestApplyTruncated`)*
3. **No network / GitHub 403 rate limit** → `check`/`update` print a per-app error, exit 1, modify nothing. *(Task 4: `TestLatestRateLimited`, Task 6: `TestCheckReportsErrorsPerApp`)*
4. **`glx add` on a file that is not an AppImage** → error, file not moved, registry unchanged. *(Task 5: `TestInstallRejectsNonAppImage`)*
5. **Second `add` of the same app under another file name (new version downloaded by hand)** → replaces the existing entry: one `.desktop`, one registry entry, old file gone. *(Task 5: `TestInstallSameAppTwice`)*

---

## File Structure

```
cmd/glx/main.go            run(args, stdin, stdout, stderr) int + dispatch
cmd/glx/commands.go        one func per subcommand
cmd/glx/main_test.go       end-to-end tests through run()
internal/desktop/          Desktop Entry parse/serialize, Exec rewrite, quoting
internal/appimage/         magic check, payload offset, .upd_info, squashfs read, fallback extract
internal/testutil/         BuildAppImage: synthetic AppImage fixtures
internal/state/            Paths from env, registry types, load/save/lock
internal/integrate/        slug, install/integrate/remove, icons, caches, binfmt wrapper
internal/source/           update-info + spec parsing, GitHub client, asset selection, version compare
internal/update/           check + safe apply
internal/doctor/           scan + fix
```

---

### Task 1: Desktop Entry parsing and Exec rewrite

**Files:**
- Create: `internal/desktop/desktop.go`, `internal/desktop/exec.go`
- Test: `internal/desktop/desktop_test.go`, `internal/desktop/exec_test.go`

**Interfaces:**
- Produces:
  - `type File struct` (unexported fields; keeps every line incl. comments, blank lines, localized keys, in order)
  - `func Parse(data []byte) (*File, error)` — error if no `[Desktop Entry]` group
  - `func (f *File) Get(group, key string) (string, bool)`
  - `func (f *File) Set(group, key, value string)` — replaces in place, else appends at end of group
  - `func (f *File) Delete(group, key string)`
  - `func (f *File) Groups() []string`
  - `func (f *File) Bytes() []byte`
  - `func QuoteArg(s string) string`
  - `func RewriteExecLine(value, exe, wrapper string) string`
  - `func RewriteExec(f *File, exe, wrapper string)` — rewrites `Exec` in every group having one; sets `TryExec=QuoteArg(exe)` in `[Desktop Entry]`.

- [ ] **Step 1: Write failing tests**

```go
func TestParseRoundTrip(t *testing.T) // input with comment, blank line, Name[fr]=, [Desktop Action new] → Bytes() == input
func TestSetGetDelete(t *testing.T)    // Set existing key keeps position; Set new key lands before next group header
func TestParseRejectsNoMainGroup(t *testing.T)

func TestRewriteExecLine(t *testing.T) {
	exe := "/home/u/AppImages/emdash.AppImage"
	cases := []struct{ in, wrapper, want string }{
		{"env DESKTOPINTEGRATION=1 Emdash --no-sandbox %U", "", exe + " --no-sandbox %U"},
		{"env DESKTOPINTEGRATION=1 io.github.mfat.sshpilot", "", exe},
		{"AppRun %F", "", exe + " %F"},
		{`"/opt/My App/run" --flag`, "", exe + " --flag"},
		{"Emdash %U", "appimage-run", "appimage-run " + exe + " %U"},
	}
	// assert RewriteExecLine(c.in, exe, c.wrapper) == c.want
}

func TestQuoteArg(t *testing.T) {
	// "/a/b"            → "/a/b"
	// "/a/My Apps/x"    → `"/a/My Apps/x"`
	// `/a/$x"y`         → `"/a/\$x\"y"`   (escape " ` $ \ inside quotes)
}

func TestRewriteExecAllGroups(t *testing.T) // main + [Desktop Action new] both rewritten; TryExec set; other keys untouched
```

- [ ] **Step 2: Run** `nix-shell --run 'go test ./internal/desktop/'` — Expected: FAIL (undefined).
- [ ] **Step 3: Implement** in the two files. Exec tokenizing: split on unquoted whitespace, honoring `"…"` with `\` escapes. Drop a leading `env` token and every following `NAME=value` token, then drop the program token; output `[wrapper] QuoteArg(exe) rest…` with remaining tokens re-emitted as in the original text.
- [ ] **Step 4: Run** same command — Expected: PASS.
- [ ] **Step 5: Commit** `feat: desktop entry parsing and Exec rewrite`.

---

### Task 2: AppImage reader + test fixture builder

**Files:**
- Create: `internal/appimage/appimage.go`, `internal/appimage/extract.go`, `internal/testutil/fakeappimage.go`
- Modify: `go.mod`, `go.sum` (add `github.com/CalebQ42/squashfs`), `default.nix` (`vendorHash`)
- Test: `internal/appimage/appimage_test.go`

**Interfaces:**
- Produces:
  - `var ErrNotAppImage = errors.New("not an AppImage")`
  - `func Check(path string) (typ int, err error)` — ELF magic + bytes 8–10 `AI\x01`/`AI\x02`
  - `func PayloadOffset(path string) (int64, error)` — `e_shoff + e_shentsize*e_shnum` (ELF64 LE)
  - `func UpdateInfo(path string) (string, error)` — `.upd_info` section, NULs trimmed, `""` if absent (use `debug/elf`)
  - `type Info struct { Type int; UpdateInfo, DesktopName string; Desktop, Icon []byte; IconExt string; UsedFallback bool }` — `IconExt` is `"png"` or `"svg"`
  - `func Inspect(ctx context.Context, path string) (*Info, error)`
  - `var Extract = func(ctx context.Context, appimage, dir string) error` — runs `appimage --appimage-extract` with `cmd.Dir = dir`, 60 s timeout; result in `dir/squashfs-root`
  - testutil: `type FakeApp struct { Name, Version, Exec, UpdateInfo string; Icon []byte; IconExt string; Type int; BadPayload bool }`; `func BuildAppImage(t *testing.T, dir, filename string, a FakeApp) string` returns path.

- [ ] **Step 1: Write the fixture builder** `BuildAppImage`: stage `<tmp>/root/` with `<slug>.desktop` (`[Desktop Entry]`, `Type=Application`, `Name=a.Name`, `Exec=a.Exec`, `Icon=<slug>`, `X-AppImage-Version=a.Version`), icon file `<slug>.<IconExt>`, and `.DirIcon` symlink → icon; run `mksquashfs root out.sqfs -noappend -quiet` (`t.Skip` if not in PATH). Write a hand-built ELF64 LE: 64-byte header (`e_ident` with `AI` + type byte at 8–10, `e_shoff`, `e_shentsize=64`, `e_shnum=3`, `e_shstrndx=1`), section data (`.shstrtab` names, `.upd_info` 1024 bytes holding `a.UpdateInfo`), then 3 section headers (null, `.shstrtab`, `.upd_info`) at `e_shoff` as the last thing in the ELF part, then append `out.sqfs` (or random bytes if `BadPayload`). Default `Type=2`, `IconExt="png"`, icon = a valid 64×64 PNG from `image/png`.
- [ ] **Step 2: Write failing tests**

```go
func TestCheck(t *testing.T)            // fixture → 2,nil; a plain text file → ErrNotAppImage; /proc/self/exe-copy ELF without AI → ErrNotAppImage
func TestPayloadOffset(t *testing.T)    // == size of the ELF part written by the builder
func TestUpdateInfo(t *testing.T)       // "gh-releases-zsync|mfat|sshpilot|latest|sshpilot-*-linux-x86_64.AppImage.zsync" round-trips; "" when empty
func TestInspectSquashfs(t *testing.T)  // DesktopName "emdash.desktop", Desktop contains "Name=Emdash", Icon == fixture PNG bytes, IconExt "png", UsedFallback false
func TestInspectSVGIcon(t *testing.T)   // IconExt "svg"
func TestInspectFallback(t *testing.T)  // BadPayload: swap Extract with a fake that writes squashfs-root/{x.desktop,.DirIcon}; UsedFallback true, fields filled
```

- [ ] **Step 3: Run** `nix-shell --run 'go test ./internal/appimage/'` — Expected: FAIL.
- [ ] **Step 4: Implement.** `Inspect`: `Check` → `UpdateInfo` → open squashfs via `io.NewSectionReader(f, off, size-off)`; take the first `*.desktop` at root; icon = `.DirIcon` (follow symlink), else `<Icon key>.png`, else `.svg`; detect svg by content (`<svg` / `<?xml`). Any squashfs error → `Extract` into `os.MkdirTemp`, read the same files from `squashfs-root`, remove the temp dir.
- [ ] **Step 5: Run** — Expected: PASS.
- [ ] **Step 6: Update `default.nix`**: set `vendorHash = pkgs.lib.fakeHash;`, run `nix-build`, copy the "got:" hash into `vendorHash`, run `nix-build` again — Expected: builds; `rm result`.
- [ ] **Step 7: Commit** `feat: read AppImage metadata without executing it`.

---

### Task 3: Paths and registry

**Files:**
- Create: `internal/state/paths.go`, `internal/state/state.go`
- Test: `internal/state/state_test.go`

**Interfaces:**
- Produces:
  - `type Paths struct { AppsDir, ApplicationsDir, IconsDir, StateFile, CacheDir string }` (`IconsDir` = `$XDG_DATA_HOME/icons/hicolor`)
  - `func PathsFromEnv() (Paths, error)`
  - `type Source struct { Type, Repo, Asset, Release, Origin string }` — json `type,repo,asset,release,origin`; `Origin` ∈ `"embedded"|"user"`; `Release` = tag name or `"latest"`
  - `type App struct { Name, Path, Desktop string; Icons []string; Version, SHA256 string; InstalledAt time.Time; Source *Source }` — json snake_case as in spec
  - `type State struct { Version int; Apps map[string]*App }`
  - `func Load(path string) (*State, error)` — missing file → `{Version:1, Apps:{}}`; unknown `version` → error
  - `func (s *State) Save(path string) error` — `MkdirAll`, write `path.tmp`, fsync, rename
  - `func Lock(path string) (unlock func(), err error)` — `syscall.Flock(LOCK_EX)` on `path + ".lock"`

- [ ] **Step 1: Write failing tests**: `TestPathsDefaults` (only HOME set → spec defaults), `TestPathsOverrides` (XDG_* and GLX_APPS_DIR honored), `TestLoadMissing`, `TestSaveLoadRoundTrip` (all fields incl. Source), `TestSaveAtomic` (no `.tmp` left), `TestLoadRejectsFutureVersion`, `TestLockExclusive` (second Lock from a goroutine blocks until unlock — use a channel + 100 ms timeout).
- [ ] **Step 2: Run** `nix-shell --run 'go test ./internal/state/'` — FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** — PASS.
- [ ] **Step 5: Commit** `feat: registry and XDG paths`.

---

### Task 4: Source parsing, GitHub client, versions

**Files:**
- Create: `internal/source/spec.go`, `internal/source/github.go`, `internal/source/version.go`
- Modify: `go.mod`/`go.sum` (`golang.org/x/mod`), `default.nix` (`vendorHash` refresh, same procedure as Task 2 Step 6)
- Test: `internal/source/*_test.go`

**Interfaces:**
- Consumes: `state.Source`
- Produces:
  - `func ParseUpdateInfo(s string) (*state.Source, error)` — only `gh-releases-zsync|owner|repo|tag|pattern` supported; returns `{Type:"github", Repo:"owner/repo", Asset:pattern minus ".zsync", Release:tag, Origin:"embedded"}`; other transports → `ErrUnsupported`; `""` → `nil, nil`
  - `func ParseSpec(spec string) (*state.Source, error)` — `github:owner/repo[#pattern]` → `Origin:"user"`, `Release:"latest"`; else error
  - `type Release struct { Tag, Version, AssetName, AssetURL string; Size int64; SHA256 string }`
  - `type GitHub struct { BaseURL, Token, Arch string; Client *http.Client }` — `BaseURL` default `https://api.github.com`, `Arch` default `runtime.GOARCH` mapped `amd64→x86_64`, `arm64→aarch64`
  - `func NewGitHub() GitHub` — reads `GITHUB_TOKEN`
  - `func (g GitHub) Latest(ctx context.Context, src state.Source) (Release, error)` — `GET /repos/{repo}/releases/latest` or `/releases/tags/{tag}`; `Version` = tag minus leading `v`; `SHA256` from an asset named `<asset>.sha256` or `SHA256SUMS*` if present (else `""`)
  - `func SelectAsset(names []string, pattern, arch string) (string, error)` — `path.Match`; empty pattern → the single name ending `.AppImage` and containing `arch`; 0 or >1 → error naming the candidates and suggesting `#pattern`
  - `func Newer(installed, latest string) bool` — semver compare (prefix `v` for `x/mod/semver`) when both valid; else `installed != latest`; `installed == ""` → true

- [ ] **Step 1: Write failing tests**: `TestParseUpdateInfo` (SSH Pilot string → repo `mfat/sshpilot`, asset `sshpilot-*-linux-x86_64.AppImage`, release `latest`; `zsync|https://…` → `ErrUnsupported`), `TestParseSpec` (`github:a/b`, `github:a/b#*.AppImage`, `gitlab:a/b` → error, `github:a` → error), `TestSelectAsset` (pattern hit; no pattern single x86_64 hit; two candidates → error mentioning both), `TestNewer` (`1.2.22`<`1.3.0`, `1.10.0`>`1.9.0`, `2024-05` vs `2024-06` → true, equal → false, `""` → true), `TestLatest` (httptest: asserts path, `Authorization: Bearer tok` when Token set, returns Release with URL/size/version), `TestLatestSHA256` (`SHA256SUMS` asset served → hash picked for the asset), `TestLatestRateLimited` (403 with `X-RateLimit-Remaining: 0` → error message contains `rate limit` and `GITHUB_TOKEN`).
- [ ] **Step 2: Run** `nix-shell --run 'go test ./internal/source/'` — FAIL.
- [ ] **Step 3: Implement.** 15 s client timeout; header `Accept: application/vnd.github+json`, `User-Agent: glx`.
- [ ] **Step 4: Run** — PASS.
- [ ] **Step 5: Commit** `feat: GitHub release source and version comparison`.

---

### Task 5: Integrate — install, (re)integrate, remove

**Files:**
- Create: `internal/integrate/slug.go`, `internal/integrate/integrate.go`, `internal/integrate/system.go`
- Test: `internal/integrate/integrate_test.go`

**Interfaces:**
- Consumes: Tasks 1–4 (`desktop.*`, `appimage.Inspect/Check`, `state.*`, `source.ParseUpdateInfo`)
- Produces:
  - `func Slug(name string) string` — lowercase, runs of non-`[a-z0-9]` → `-`, trimmed; `"SSH Pilot"`→`ssh-pilot`
  - `type Options struct { ID string; Keep bool; Source *state.Source }`
  - `func Install(ctx context.Context, p state.Paths, st *state.State, file string, opt Options) (id string, err error)` — mutates `st`; caller saves
  - `func Integrate(p state.Paths, id string, app *state.App, info *appimage.Info) error` — writes `.desktop` + icon, sets `app.Desktop`, `app.Icons`; removes previous icons not rewritten
  - `func Remove(p state.Paths, st *state.State, id string, keepFile bool) error`
  - `var BinfmtDir = "/proc/sys/fs/binfmt_misc"`; `func Wrapper() string` — `""` if `BinfmtDir/appimage_type_2` exists, else `"appimage-run"` if `exec.LookPath` finds it, else `""`
  - `func RefreshCaches(p state.Paths)` — best effort `update-desktop-database <ApplicationsDir>`, `gtk-update-icon-cache -f -t <IconsDir>`; errors ignored

Install order (nothing touched until checks pass): `Check` → `Inspect` → compute id → if `st.Apps[id]` exists, `Remove(…, keepFile=false)` unless its `Path` equals the destination → move (`os.Rename`, fallback copy+remove across devices) or copy (`Keep`) to `AppsDir/<id>.AppImage`, `chmod 0755` → `Integrate` → `sha256` → registry entry with `Version` = `X-AppImage-Version`, `Source` = `opt.Source` ?? `ParseUpdateInfo(info.UpdateInfo)` → `RefreshCaches`.

`.desktop` generation: `desktop.Parse(info.Desktop)` → `RewriteExec(f, path, Wrapper())` → `Set Icon=glx-<id>`, `Set X-Glx-Id=<id>` → delete every `X-AppImage-*` key except `X-AppImage-Version` → write `ApplicationsDir/glx-<id>.desktop` (0644). Icon size via `image.DecodeConfig` → `<w>x<h>` dir; svg → `scalable`.

- [ ] **Step 1: Write failing tests** (set `BinfmtDir` to a temp dir containing `appimage_type_2` unless testing the wrapper):

```go
func TestSlug(t *testing.T)                    // "SSH Pilot"→"ssh-pilot", "Emdash"→"emdash", "  Foo__Bar 2 "→"foo-bar-2"
func TestInstall(t *testing.T)                 // fixture Name "Emdash", Exec "env DESKTOPINTEGRATION=1 Emdash --no-sandbox %U"
	// → file at AppsDir/emdash.AppImage (0755), source file gone
	// → ApplicationsDir/glx-emdash.desktop: Exec == path+" --no-sandbox %U", TryExec == path, Icon == "glx-emdash", X-Glx-Id == "emdash"
	// → icon at IconsDir/64x64/apps/glx-emdash.png
	// → st.Apps["emdash"].Version == fixture version
	// → if desktop-file-validate in PATH: it exits 0 on the file
func TestInstallKeep(t *testing.T)             // source file still exists
func TestInstallEmbeddedSource(t *testing.T)   // UpdateInfo set → Source.Origin "embedded"; opt.Source given → wins, Origin "user"
func TestInstallSameAppTwice(t *testing.T)     // add v1 as "a.AppImage", then v2 as "b.AppImage": exactly 1 glx-*.desktop, 1 registry entry, Version v2, only emdash.AppImage in AppsDir
func TestInstallPathWithSpaces(t *testing.T)   // GLX_APPS_DIR contains a space → Exec starts with `"`…`"`, TryExec quoted
func TestInstallRejectsNonAppImage(t *testing.T) // text file → ErrNotAppImage; file still at source; st.Apps empty; ApplicationsDir has no glx-*
func TestWrapper(t *testing.T)                 // empty BinfmtDir + fake appimage-run on PATH → Exec starts with "appimage-run "
func TestRemove(t *testing.T)                  // AppImage, desktop, icons, registry entry gone; keepFile=true keeps the AppImage
```

- [ ] **Step 2: Run** `nix-shell --run 'go test ./internal/integrate/'` — FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** — PASS.
- [ ] **Step 5: Commit** `feat: install, integrate and remove AppImages`.

---

### Task 6: Update — check and safe apply

**Files:**
- Create: `internal/update/update.go`
- Test: `internal/update/update_test.go`

**Interfaces:**
- Consumes: `source.GitHub.Latest`, `source.Newer`, `appimage.Check/Inspect`, `integrate.Integrate/RefreshCaches`, `state.*`
- Produces:
  - `type Latester interface { Latest(ctx context.Context, src state.Source) (source.Release, error) }` (satisfied by `source.GitHub`)
  - `type Result struct { ID, Installed, Latest string; Available bool; Release source.Release; Err error }` — `Err == ErrNoSource` when the app has no source
  - `var ErrNoSource = errors.New("no update source")`
  - `func Check(ctx context.Context, l Latester, st *state.State, ids []string) []Result` — `ids` empty = all, sorted by id; unknown id → Result with error
  - `func Apply(ctx context.Context, p state.Paths, st *state.State, client *http.Client, r Result) error`

Apply sequence: download `r.Release.AssetURL` to `AppsDir/.<id>.AppImage.part` → size must equal `Release.Size` when > 0 → `sha256` must equal `Release.SHA256` when non-empty → `appimage.Check` → `chmod 0755` → `appimage.Inspect` → `os.Rename(part, app.Path)` → `integrate.Integrate` → update `Version = Release.Version`, `SHA256`, `InstalledAt` → `RefreshCaches`. Any error before the rename: remove `.part`, return error, `st` and files untouched.

- [ ] **Step 1: Write failing tests** (fake `Latester`; `httptest` serves the asset bytes built with `testutil.BuildAppImage`):

```go
func TestCheck(t *testing.T)                    // installed 1.0.0, latest 1.1.0 → Available; same → not; app without Source → Err == ErrNoSource
func TestCheckReportsErrorsPerApp(t *testing.T) // Latester errors for one app → its Result.Err set, other app still checked
func TestApply(t *testing.T)                    // after Apply: file bytes == served v2, registry Version "1.1.0", desktop Exec still points to same path, no .part left
func TestApplyRejectsNonAppImage(t *testing.T)  // server returns "<html>…" → error; original file bytes unchanged; registry unchanged; no .part
func TestApplyTruncated(t *testing.T)           // Release.Size larger than served body → error, same guarantees
func TestApplyBadChecksum(t *testing.T)         // SHA256 mismatch → error, same guarantees
```

- [ ] **Step 2: Run** `nix-shell --run 'go test ./internal/update/'` — FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** — PASS.
- [ ] **Step 5: Commit** `feat: check and apply updates safely`.

---

### Task 7: Doctor — adopt existing AppImages, clean Gear Lever leftovers

**Files:**
- Create: `internal/doctor/doctor.go`
- Test: `internal/doctor/doctor_test.go`

**Interfaces:**
- Consumes: `integrate.Install/Integrate`, `appimage.Inspect`, `desktop.Parse/Get`, `state.*`
- Produces:
  - `type Kind string` with consts `Unmanaged = "unmanaged-appimage"`, `Foreign = "foreign-desktop"`, `MissingFile = "missing-appimage"`, `BrokenDesktop = "broken-desktop"`
  - `type Issue struct { Kind Kind; ID, Path, Detail string; Related []string }` — `Related`: icon files to delete with a foreign desktop
  - `func Scan(p state.Paths, st *state.State) ([]Issue, error)`
  - `func Fix(ctx context.Context, p state.Paths, st *state.State, issues []Issue, confirm func(prompt string, files []string) bool) error`

Scan rules:
- `Unmanaged`: regular file in `AppsDir` (not dot-file) that `appimage.Check` accepts and whose path is no `App.Path`.
- `Foreign`: file in `ApplicationsDir` not named `glx-*.desktop` where `Exec` or `Icon` contains `AppsDir`, or has key `X-AppImage-Name`. `Related` = the `Icon` value if it is an absolute path inside `AppsDir/.icons` (plus same path with `.png`/`.svg` appended if those exist).
- `MissingFile`: registry entry whose `Path` doesn't exist.
- `BrokenDesktop`: registry entry whose `.desktop` is missing, or whose first `Exec` token (after an optional `appimage-run`) unquoted ≠ `Path`.

Fix rules: `Unmanaged` → `integrate.Install(ctx, p, st, path, Options{})` (moves it to `<id>.AppImage`; Install's same-id replace makes duplicates collapse). `Foreign` → collect all into one `confirm("Supprimer ces fichiers créés par un autre outil ?", files)`; only on `true` delete them, then remove `AppsDir/.icons` if empty. `MissingFile` → `confirm` then drop desktop/icons/registry entry (`integrate.Remove` with keepFile). `BrokenDesktop` → `Inspect` + `Integrate`. Run Unmanaged fixes before Foreign.

- [ ] **Step 1: Write failing test** `TestDoctorGearLeverMess` reproducing the real machine: `AppsDir` with `emdash.appimage` (fixture Name "Emdash") and `ssh_pilot.appimage` (fixture Name "SSH Pilot", UpdateInfo = SSH Pilot string); `ApplicationsDir` with `emdash.desktop`, `emdash.appimage_1.desktop`, `emdash.appimage_2.desktop`, `emdash.appimage_1_2_22.desktop` (`Exec=env DESKTOPINTEGRATION=1 Emdash --no-sandbox %U`, `Icon=<AppsDir>/.icons/emdash…`, `X-AppImage-Name=Emdash`), `ssh_pilot.desktop`, plus an unrelated `firefox.desktop`; icons in `AppsDir/.icons/`. Assert `Scan` → 2 Unmanaged + 5 Foreign. After `Fix` with confirm=true: registry has exactly `emdash`, `ssh-pilot` (`ssh-pilot` Source.Repo `mfat/sshpilot`); `ApplicationsDir` = `{glx-emdash.desktop, glx-ssh-pilot.desktop, firefox.desktop}`; `AppsDir/.icons` gone; second `Scan` → no issues.
- [ ] **Step 2: Write failing tests** `TestFixDeclined` (confirm=false → foreign files all still present), `TestScanBrokenDesktop` (edit glx desktop's Exec → `BrokenDesktop`; Fix restores it), `TestScanMissingFile`.
- [ ] **Step 3: Run** `nix-shell --run 'go test ./internal/doctor/'` — FAIL.
- [ ] **Step 4: Implement.**
- [ ] **Step 5: Run** — PASS.
- [ ] **Step 6: Commit** `feat: doctor adopts AppImages and cleans foreign entries`.

---

### Task 8: CLI

**Files:**
- Modify: `cmd/glx/main.go`
- Create: `cmd/glx/commands.go`
- Test: `cmd/glx/main_test.go`

**Interfaces:**
- Consumes: everything above.
- Produces: `func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int`; `main` = `os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))`. `var newLatester = func() update.Latester { return source.NewGitHub() }` and `var httpClient = http.DefaultClient` for tests.

Commands and flags exactly as spec table: `add <file> [--id] [--source] [--keep] [--yes]`, `list [--json]`, `info <id> [--json]`, `remove <id> [--keep-file] [--yes]`, `source <id> <spec>|--clear`, `check [id…] [--json]`, `update [id…|--all] [--yes]`, `doctor [--fix] [--yes]`, `version`, `help`. Flags may follow positional args (parse flags from the arg list in any order). Every mutating command: `state.Lock` → `Load` → act → `Save`. Confirmations read `o/n` from stdin (default no); `--yes` skips them. `add` of an existing id prompts "Remplacer <id> ?". `update` with no ids and no `--all` → usage error (2). Errors: `glx: <message>` on stderr. `list` text: columns `ID  NOM  VERSION  SOURCE` (`SOURCE` = `owner/repo` or `-`); `--json` = the `Apps` map. `check` text: `<id>  <installed> → <latest>` / `<id>  à jour` / `<id>  pas de source — glx source <id> github:owner/repo` / `<id>  erreur: …`; exit 1 if any Result has an error other than `ErrNoSource`.

- [ ] **Step 1: Write failing tests** through `run()` with temp env: `TestUsage` (no args / unknown command → 2), `TestAddListInfoRemove` (add fixture, `list` contains `emdash`, `list --json` parses, `info emdash` shows path, `remove emdash --yes` → list empty), `TestAddReplacePrompt` (stdin `n\n` → nothing changed, exit 1; `--yes` → replaced), `TestSourceSetClear`, `TestCheckAndUpdate` (fake Latester + httptest asset: `check` prints `1.0.0 → 1.1.0`; `update` without args → 2; `update --all --yes` → version updated), `TestDoctorDryRunChangesNothing` (`doctor` without `--fix` lists issues, files untouched), `TestFlagsAfterArgs` (`add file.AppImage --keep`).
- [ ] **Step 2: Run** `nix-shell --run 'go test ./cmd/glx/'` — FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run full suite** `nix-shell --run 'go vet ./... && golangci-lint run && go test ./...'` — all PASS, no lint findings.
- [ ] **Step 5: Commit** `feat: glx command-line interface`.

---

### Task 9: Package and validate on the real machine

**Files:**
- Modify: `default.nix` (only if `vendorHash` changed), `README.md` (create: install, commands, one example per command, `GITHUB_TOKEN`)

- [ ] **Step 1:** `nix-build && ./result/bin/glx version` — Expected: `glx 0.1.0`.
- [ ] **Step 2: Back up first.** `tar czf ~/glx-backup-$(date +%F).tgz -C ~ AppImages .local/share/applications` — Expected: archive exists.
- [ ] **Step 3: Dry run** `./result/bin/glx doctor` — Expected: 2 unmanaged (`emdash.appimage`, `ssh_pilot.appimage`) and 5 foreign desktops. **Stop and show the output to the user; continue only with their go-ahead.**
- [ ] **Step 4:** `./result/bin/glx doctor --fix` (answer the prompt), then `./result/bin/glx list` — Expected: `emdash` and `ssh-pilot`; `desktop-file-validate ~/.local/share/applications/glx-*.desktop` exits 0; `grep ^Exec ~/.local/share/applications/glx-*.desktop` shows `~/AppImages/…AppImage` paths.
- [ ] **Step 5:** `./result/bin/glx check` — Expected: `ssh-pilot` shows a version line, `emdash` shows "pas de source". Ask the user for Emdash's GitHub repo, then `glx source emdash github:<owner>/<repo>` and `glx check emdash`.
- [ ] **Step 6:** Ask the user to launch both apps from the application menu and confirm.
- [ ] **Step 7: Commit** `chore: README and packaging`.
