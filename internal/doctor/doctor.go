// Package doctor finds and repairs inconsistencies: AppImages glx does not
// manage yet, menu entries left by other tools, and broken registry entries.
package doctor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"glx/internal/appimage"
	"glx/internal/desktop"
	"glx/internal/integrate"
	"glx/internal/state"
)

// Kind classifies an Issue.
type Kind string

const (
	Unmanaged     Kind = "unmanaged-appimage"
	Foreign       Kind = "foreign-desktop"
	MissingFile   Kind = "missing-appimage"
	BrokenDesktop Kind = "broken-desktop"
)

// Issue is one problem found by Scan.
type Issue struct {
	Kind    Kind
	ID      string   // registry id, for MissingFile and BrokenDesktop
	Path    string   // file concerned
	Detail  string   // human explanation
	Related []string // icons deleted along with a Foreign desktop file
}

// Scan inspects AppsDir, ApplicationsDir and the registry. It changes nothing.
func Scan(p state.Paths, st *state.State) ([]Issue, error) {
	var issues []Issue
	managed := map[string]bool{}
	for _, a := range st.Apps {
		managed[a.Path] = true
	}

	entries, err := os.ReadDir(p.AppsDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		path := filepath.Join(p.AppsDir, e.Name())
		if strings.HasPrefix(e.Name(), ".") || !e.Type().IsRegular() || managed[path] {
			continue
		}
		if _, err := appimage.Check(path); err == nil {
			issues = append(issues, Issue{Kind: Unmanaged, Path: path, Detail: "AppImage not managed by glx"})
		}
	}

	desks, err := os.ReadDir(p.ApplicationsDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, e := range desks {
		name := e.Name()
		if !strings.HasSuffix(name, ".desktop") || strings.HasPrefix(name, "glx-") {
			continue
		}
		path := filepath.Join(p.ApplicationsDir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		df, err := desktop.Parse(data)
		if err != nil {
			continue
		}
		exec, _ := df.Get(desktop.MainGroup, "Exec")
		icon, _ := df.Get(desktop.MainGroup, "Icon")
		_, hasName := df.Get(desktop.MainGroup, "X-AppImage-Name")
		if !hasName && !strings.Contains(exec, p.AppsDir) && !strings.Contains(icon, p.AppsDir) {
			continue
		}
		issues = append(issues, Issue{Kind: Foreign, Path: path, Detail: "menu entry for an AppImage, not created by glx", Related: relatedIcons(p, icon)})
	}

	ids := make([]string, 0, len(st.Apps))
	for id := range st.Apps {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		a := st.Apps[id]
		if _, err := os.Stat(a.Path); err != nil {
			issues = append(issues, Issue{Kind: MissingFile, ID: id, Path: a.Path, Detail: "AppImage file is missing"})
			continue
		}
		if detail := desktopProblem(a); detail != "" {
			issues = append(issues, Issue{Kind: BrokenDesktop, ID: id, Path: a.Desktop, Detail: detail})
		}
	}
	return issues, nil
}

// adopt installs an unmanaged AppImage in place, refusing to replace an app
// glx already manages (e.g. an older leftover of the same application).
func adopt(ctx context.Context, p state.Paths, st *state.State, path string) error {
	info, err := appimage.Inspect(ctx, path)
	if err != nil {
		return err
	}
	id, _, err := integrate.ResolveID(info, path, "")
	if err != nil {
		return err
	}
	if a, ok := st.Apps[id]; ok {
		return fmt.Errorf("%s: same application as %s (%s), already managed; delete it or add it with glx add --id", path, id, a.Path)
	}
	_, err = integrate.Install(ctx, p, st, path, integrate.Options{})
	return err
}

func relatedIcons(p state.Paths, icon string) []string {
	dir := filepath.Join(p.AppsDir, ".icons") + string(filepath.Separator)
	if !strings.HasPrefix(icon, dir) {
		return nil
	}
	var out []string
	for _, c := range []string{icon, icon + ".png", icon + ".svg"} {
		if _, err := os.Stat(c); err == nil {
			out = append(out, c)
		}
	}
	return out
}

func desktopProblem(a *state.App) string {
	data, err := os.ReadFile(a.Desktop)
	if err != nil {
		return "menu entry is missing"
	}
	df, err := desktop.Parse(data)
	if err != nil {
		return "menu entry is unreadable"
	}
	exec, ok := df.Get(desktop.MainGroup, "Exec")
	if !ok || desktop.RewriteExecLine(exec, a.Path, integrate.Wrapper()) != exec {
		return "menu entry does not launch " + a.Path
	}
	return ""
}

// Fix repairs issues. Files glx did not create are only deleted when confirm
// returns true. Unmanaged AppImages are adopted first.
func Fix(ctx context.Context, p state.Paths, st *state.State, issues []Issue, confirm func(prompt string, files []string) bool) error {
	var errs []error
	for _, is := range issues {
		if is.Kind == Unmanaged {
			if err := adopt(ctx, p, st, is.Path); err != nil {
				errs = append(errs, err)
			}
		}
	}
	adoptFailed := len(errs) > 0
	for _, is := range issues {
		switch is.Kind {
		case BrokenDesktop:
			a := st.Apps[is.ID]
			if a == nil {
				continue
			}
			info, err := appimage.Inspect(ctx, a.Path)
			if err == nil {
				err = integrate.Integrate(p, is.ID, a, info)
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", is.ID, err))
			}
		case MissingFile:
			if st.Apps[is.ID] != nil && confirm(fmt.Sprintf("Retirer %s (fichier introuvable) ?", is.ID), []string{is.Path}) {
				if err := integrate.Remove(p, st, is.ID, true); err != nil {
					errs = append(errs, err)
				}
			}
		}
	}
	var foreign []string
	for _, is := range issues {
		if is.Kind == Foreign {
			foreign = append(foreign, is.Path)
			foreign = append(foreign, is.Related...)
		}
	}
	if len(foreign) > 0 && adoptFailed {
		errs = append(errs, errors.New("menu entries of other tools kept because an AppImage could not be adopted"))
	} else if len(foreign) > 0 && confirm("Supprimer ces fichiers créés par un autre outil ?", foreign) {
		for _, f := range foreign {
			if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
			}
		}
		_ = os.Remove(filepath.Join(p.AppsDir, ".icons")) // only succeeds when empty
		integrate.RefreshCaches(p)
	}
	return errors.Join(errs...)
}
