# glx

Gestionnaire d'AppImage en ligne de commande, alternative fiable à Gear Lever.

- Range les AppImage dans `~/AppImages/<id>.AppImage`.
- Crée une entrée de menu `glx-<id>.desktop` dont `Exec` pointe **toujours** vers l'AppImage installée.
- Tient son propre registre (`~/.local/share/glx/state.json`) : pas de doublon, `list` dit exactement ce qui est installé.
- Met à jour depuis les releases GitHub ; une mise à jour ratée laisse l'ancienne version intacte.
- Lit l'AppImage sans l'exécuter (squashfs) ; repli sur `--appimage-extract` si nécessaire.

## Installation (NixOS)

```bash
nix-build            # → ./result/bin/glx
nix --extra-experimental-features nix-command profile add $(nix-build --no-out-link --argstr commit $(git rev-parse --short HEAD))
```

## Développement

```bash
nix-shell            # Go, gopls, golangci-lint, mksquashfs, desktop-file-utils…
go test ./...
golangci-lint run ./...
```

Après un changement de `go.mod`, recalculer `vendorHash` dans `default.nix` (mettre `pkgs.lib.fakeHash`, lancer `nix-build`, recopier le hash « got: »).

## Commandes

```bash
glx add ~/Téléchargements/Emdash-1.2.22.AppImage      # déplace, intègre au menu (--keep pour copier)
glx add app.AppImage --source github:owner/repo        # avec une source de mise à jour
glx list                                               # tableau ; --json pour un script
glx info emdash                                        # détail + vérification des fichiers
glx source emdash github:owner/repo#'*x86_64.AppImage' # déclarer la source (motif optionnel)
glx source emdash --clear
glx check                                              # versions disponibles, ne télécharge rien
glx update emdash                                      # ou : glx update --all --yes
glx remove emdash                                      # --keep-file pour garder l'AppImage
glx doctor                                             # diagnostic (ne modifie rien)
glx doctor --fix                                       # adopte les AppImage de ~/AppImages, nettoie les entrées d'autres outils
glx self-update                                        # met glx lui-même à jour depuis GitHub (main)
```

`glx self-update` clone la branche `main` du dépôt (`--repo` ou `GLX_REPO` pour en choisir un autre), la compile avec `nix-build` puis remplace l'entrée `glx` de votre profil Nix. Si l'installation échoue, l'ancienne version est réinstallée.

Les AppImage qui embarquent leurs infos de mise à jour (`gh-releases-zsync|…`) sont détectées automatiquement ; pour les autres, `glx source`.

## Variables d'environnement

| Variable | Rôle |
|---|---|
| `GLX_APPS_DIR` | dossier des AppImage (défaut `~/AppImages`) |
| `GITHUB_TOKEN` | relève la limite de l'API GitHub (60 requêtes/heure sans) |
| `XDG_DATA_HOME`, `XDG_CACHE_HOME` | emplacements standard |
