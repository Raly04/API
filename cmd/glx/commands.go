package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"text/tabwriter"

	"glx/internal/appimage"
	"glx/internal/doctor"
	"glx/internal/integrate"
	"glx/internal/selfupdate"
	"glx/internal/source"
	"glx/internal/state"
	"glx/internal/update"
)

// withState runs fn with the registry locked and loaded; it saves when save is true.
func withState(save bool, fn func(p state.Paths, st *state.State) error) error {
	p, err := state.PathsFromEnv()
	if err != nil {
		return err
	}
	if save {
		unlock, err := state.Lock(p.StateFile)
		if err != nil {
			return err
		}
		defer unlock()
	}
	st, err := state.Load(p.StateFile)
	if err != nil {
		return err
	}
	ferr := fn(p, st)
	if save {
		if err := st.Save(p.StateFile); err != nil {
			return errors.Join(ferr, err)
		}
	}
	return ferr
}

func sortedIDs(st *state.State) []string {
	ids := make([]string, 0, len(st.Apps))
	for id := range st.Apps {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func sourceLabel(s *state.Source) string {
	if s == nil {
		return "-"
	}
	return s.Repo
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func (c *cli) printJSON(v any) error {
	enc := json.NewEncoder(c.out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func (c *cli) add(args []string) error {
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	id := fs.String("id", "", "")
	spec := fs.String("source", "", "")
	keep := fs.Bool("keep", false, "")
	yes := fs.Bool("yes", false, "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errUsage{"usage : glx add <fichier> [--id ID] [--source github:owner/repo] [--keep] [--yes]"}
	}
	opt := integrate.Options{ID: *id, Keep: *keep}
	if *spec != "" {
		if opt.Source, err = source.ParseSpec(*spec); err != nil {
			return err
		}
	}
	ctx := context.Background()
	return withState(true, func(p state.Paths, st *state.State) error {
		info, err := appimage.Inspect(ctx, pos[0])
		if err != nil {
			return err
		}
		if info.UsedFallback {
			fmt.Fprintln(c.out, "Lecture directe impossible : contenu extrait avec --appimage-extract.")
		}
		rid, _, err := integrate.ResolveID(info, pos[0], *id)
		if err != nil {
			return err
		}
		if old, ok := st.Apps[rid]; ok && !*yes && !c.confirm(fmt.Sprintf("%s est déjà installé (%s). Remplacer ?", rid, orDash(old.Version))) {
			return errDeclined
		}
		rid, err = integrate.Install(ctx, p, st, pos[0], opt)
		if err != nil {
			return err
		}
		a := st.Apps[rid]
		fmt.Fprintf(c.out, "%s %s installé : %s\n", rid, orDash(a.Version), a.Path)
		return nil
	})
}

func (c *cli) list(args []string) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "")
	if pos, err := parse(fs, args); err != nil {
		return err
	} else if len(pos) > 0 {
		return errUsage{"usage : glx list [--json]"}
	}
	return withState(false, func(p state.Paths, st *state.State) error {
		if *asJSON {
			return c.printJSON(st.Apps)
		}
		if len(st.Apps) == 0 {
			fmt.Fprintln(c.out, "Aucune AppImage installée. Ajoutez-en une avec : glx add <fichier>")
			return nil
		}
		w := tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tNOM\tVERSION\tSOURCE")
		for _, id := range sortedIDs(st) {
			a := st.Apps[id]
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", id, a.Name, orDash(a.Version), sourceLabel(a.Source))
		}
		return w.Flush()
	})
}

func (c *cli) info(args []string) error {
	fs := flag.NewFlagSet("info", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errUsage{"usage : glx info <id> [--json]"}
	}
	return withState(false, func(p state.Paths, st *state.State) error {
		a, ok := st.Apps[pos[0]]
		if !ok {
			return fmt.Errorf("%s : non installé", pos[0])
		}
		if *asJSON {
			return c.printJSON(a)
		}
		exists := func(f string) string {
			if _, err := os.Stat(f); err != nil {
				return "  (ABSENT)"
			}
			return ""
		}
		fmt.Fprintf(c.out, "ID        %s\nNom       %s\nVersion   %s\nFichier   %s%s\nMenu      %s%s\n",
			pos[0], a.Name, orDash(a.Version), a.Path, exists(a.Path), a.Desktop, exists(a.Desktop))
		for _, i := range a.Icons {
			fmt.Fprintf(c.out, "Icône     %s%s\n", i, exists(i))
		}
		src := "-"
		if a.Source != nil {
			src = fmt.Sprintf("github:%s (release %s, motif %q, %s)", a.Source.Repo, a.Source.Release, a.Source.Asset, a.Source.Origin)
		}
		fmt.Fprintf(c.out, "Source    %s\nSHA-256   %s\nInstallé  %s\n", src, a.SHA256, a.InstalledAt.Local().Format("2006-01-02 15:04"))
		return nil
	})
}

func (c *cli) remove(args []string) error {
	fs := flag.NewFlagSet("remove", flag.ContinueOnError)
	keepFile := fs.Bool("keep-file", false, "")
	yes := fs.Bool("yes", false, "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errUsage{"usage : glx remove <id> [--keep-file] [--yes]"}
	}
	return withState(true, func(p state.Paths, st *state.State) error {
		if _, ok := st.Apps[pos[0]]; !ok {
			return fmt.Errorf("%s : non installé", pos[0])
		}
		if !*yes && !c.confirm(fmt.Sprintf("Supprimer %s ?", pos[0])) {
			return errDeclined
		}
		if err := integrate.Remove(p, st, pos[0], *keepFile); err != nil {
			return err
		}
		fmt.Fprintf(c.out, "%s supprimé.\n", pos[0])
		return nil
	})
}

func (c *cli) source(args []string) error {
	fs := flag.NewFlagSet("source", flag.ContinueOnError)
	clear := fs.Bool("clear", false, "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if (*clear && len(pos) != 1) || (!*clear && len(pos) != 2) {
		return errUsage{"usage : glx source <id> github:owner/repo[#motif] | glx source <id> --clear"}
	}
	var src *state.Source
	if !*clear {
		if src, err = source.ParseSpec(pos[1]); err != nil {
			return err
		}
	}
	return withState(true, func(p state.Paths, st *state.State) error {
		a, ok := st.Apps[pos[0]]
		if !ok {
			return fmt.Errorf("%s : non installé", pos[0])
		}
		a.Source = src
		if src == nil {
			fmt.Fprintf(c.out, "%s : source retirée.\n", pos[0])
		} else {
			fmt.Fprintf(c.out, "%s : source github:%s\n", pos[0], src.Repo)
		}
		return nil
	})
}

func (c *cli) printResult(r update.Result) {
	switch {
	case errors.Is(r.Err, update.ErrNoSource):
		fmt.Fprintf(c.out, "%s  pas de source — glx source %s github:owner/repo\n", r.ID, r.ID)
	case r.Err != nil:
		fmt.Fprintf(c.out, "%s  erreur : %v\n", r.ID, r.Err)
	case r.Available:
		fmt.Fprintf(c.out, "%s  %s → %s\n", r.ID, orDash(r.Installed), r.Latest)
	default:
		fmt.Fprintf(c.out, "%s  à jour (%s)\n", r.ID, orDash(r.Installed))
	}
}

func hasRealError(rs []update.Result) bool {
	for _, r := range rs {
		if r.Err != nil && !errors.Is(r.Err, update.ErrNoSource) {
			return true
		}
	}
	return false
}

func (c *cli) check(args []string) error {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "")
	ids, err := parse(fs, args)
	if err != nil {
		return err
	}
	return withState(false, func(p state.Paths, st *state.State) error {
		rs := update.Check(context.Background(), newLatester(), st, ids)
		if *asJSON {
			type row struct {
				ID        string `json:"id"`
				Installed string `json:"installed"`
				Latest    string `json:"latest"`
				Available bool   `json:"available"`
				Error     string `json:"error,omitempty"`
			}
			rows := make([]row, len(rs))
			for i, r := range rs {
				rows[i] = row{ID: r.ID, Installed: r.Installed, Latest: r.Latest, Available: r.Available}
				if r.Err != nil {
					rows[i].Error = r.Err.Error()
				}
			}
			if err := c.printJSON(rows); err != nil {
				return err
			}
		} else {
			if len(rs) == 0 {
				fmt.Fprintln(c.out, "Aucune AppImage installée.")
			}
			for _, r := range rs {
				c.printResult(r)
			}
		}
		if hasRealError(rs) {
			return errors.New("certaines vérifications ont échoué")
		}
		return nil
	})
}

func (c *cli) update(args []string) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	all := fs.Bool("all", false, "")
	yes := fs.Bool("yes", false, "")
	ids, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(ids) == 0 && !*all || len(ids) > 0 && *all {
		return errUsage{"usage : glx update <id…> | glx update --all [--yes]"}
	}
	ctx := context.Background()
	return withState(true, func(p state.Paths, st *state.State) error {
		rs := update.Check(ctx, newLatester(), st, ids)
		var errs []error
		updated := 0
		for _, r := range rs {
			if r.Err != nil || !r.Available {
				c.printResult(r)
				if r.Err != nil && !errors.Is(r.Err, update.ErrNoSource) {
					errs = append(errs, r.Err)
				}
				continue
			}
			if !*yes && !c.confirm(fmt.Sprintf("Mettre à jour %s %s → %s ?", r.ID, orDash(r.Installed), r.Latest)) {
				continue
			}
			fmt.Fprintf(c.out, "%s : téléchargement de %s…\n", r.ID, r.Release.AssetName)
			if err := update.Apply(ctx, p, st, httpClient, r); err != nil {
				fmt.Fprintf(c.out, "%s  erreur : %v\n", r.ID, err)
				errs = append(errs, err)
				continue
			}
			updated++
			fmt.Fprintf(c.out, "%s  mis à jour en %s\n", r.ID, r.Latest)
		}
		if updated == 0 && len(errs) == 0 {
			fmt.Fprintln(c.out, "Rien à mettre à jour.")
		}
		if len(errs) > 0 {
			return fmt.Errorf("%d mise(s) à jour en échec", len(errs))
		}
		return nil
	})
}

var kindLabel = map[doctor.Kind]string{
	doctor.Unmanaged:     "AppImage non gérée",
	doctor.Foreign:       "entrée de menu d'un autre outil",
	doctor.MissingFile:   "fichier AppImage introuvable",
	doctor.BrokenDesktop: "entrée de menu cassée",
}

func (c *cli) doctor(args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fix := fs.Bool("fix", false, "")
	yes := fs.Bool("yes", false, "")
	if pos, err := parse(fs, args); err != nil {
		return err
	} else if len(pos) > 0 {
		return errUsage{"usage : glx doctor [--fix] [--yes]"}
	}
	return withState(*fix, func(p state.Paths, st *state.State) error {
		issues, err := doctor.Scan(p, st)
		if err != nil {
			return err
		}
		if len(issues) == 0 {
			fmt.Fprintln(c.out, "Aucun problème trouvé.")
			return nil
		}
		for _, is := range issues {
			fmt.Fprintf(c.out, "- %s : %s\n", kindLabel[is.Kind], is.Path)
			for _, r := range is.Related {
				fmt.Fprintf(c.out, "    + %s\n", r)
			}
		}
		if !*fix {
			fmt.Fprintln(c.out, "\nLancez « glx doctor --fix » pour corriger.")
			return nil
		}
		confirm := func(prompt string, files []string) bool {
			if *yes {
				return true
			}
			fmt.Fprintln(c.out)
			for _, f := range files {
				fmt.Fprintf(c.out, "  %s\n", f)
			}
			return c.confirm(prompt)
		}
		if err := doctor.Fix(context.Background(), p, st, issues, confirm); err != nil {
			return err
		}
		fmt.Fprintln(c.out, "Corrections appliquées.")
		return nil
	})
}

const defaultRepo = "https://github.com/Raly04/API.git"

func (c *cli) selfUpdate(args []string) error {
	fs := flag.NewFlagSet("self-update", flag.ContinueOnError)
	repo := fs.String("repo", "", "")
	if pos, err := parse(fs, args); err != nil {
		return err
	} else if len(pos) > 0 {
		return errUsage{"usage : glx self-update [--repo URL]"}
	}
	if *repo == "" {
		*repo = os.Getenv("GLX_REPO")
	}
	if *repo == "" {
		*repo = defaultRepo
	}
	p, err := state.PathsFromEnv()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Récupération de %s (branche main)…\n", *repo)
	res, err := runSelfUpdate(context.Background(), selfupdate.Options{
		Repo: *repo, CacheDir: p.CacheDir, Commit: commit, Executable: exe, Run: selfupdate.Exec,
	})
	if err != nil {
		return err
	}
	if !res.Updated {
		fmt.Fprintf(c.out, "glx est déjà à jour (%s).\n", res.New)
		return nil
	}
	fmt.Fprintf(c.out, "glx mis à jour : %s → %s\n", res.Old, res.New)
	return nil
}
