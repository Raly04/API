# glx — gestionnaire d'AppImage en ligne de commande

*Design — 2026-12-22. Nom `glx` provisoire.*

## Intention

Remplacer Gear Lever par un outil en ligne de commande **fiable**. Constat sur la machine de l'utilisateur (NixOS) :

- les entrées de menu créées par Gear Lever ne lancent pas l'AppImage : `Exec=env DESKTOPINTEGRATION=1 Emdash --no-sandbox %U` au lieu du chemin du fichier ;
- une app ajoutée n'apparaît pas dans la liste de Gear Lever (il déduit ses apps des `.desktop`, qui sont faux) ;
- Emdash est intégré 4 fois (`emdash.desktop`, `emdash.appimage_1`, `_2`, `_1_2_22`).

Succès = ajouter une AppImage produit **toujours** une entrée de menu qui fonctionne, sans doublon ; `list` dit exactement ce qui est installé ; `remove` nettoie tout ; `update` récupère les nouvelles versions.

## Objectifs

- `add`, `list`, `remove`, `update`, `check`, `source`, `doctor`, `info` (détail plus bas).
- Registre propre à l'outil = source de vérité (jamais déduit des `.desktop`).
- Opérations idempotentes : ré-ajouter la même app la remplace, ne la duplique pas.
- Mises à jour via les releases GitHub, téléchargement complet.
- Reprendre proprement les AppImage déjà présentes (`~/AppImages`) et nettoyer les entrées cassées/dupliquées laissées par Gear Lever.
- Un seul binaire statique, empaqueté avec Nix (`default.nix`, flakes désactivés sur la machine).

## Non-objectifs (v1)

- Interface graphique ou TUI plein écran.
- Mises à jour delta zsync (téléchargement complet seulement ; extensible plus tard).
- Plusieurs versions installées côte à côte d'une même app.
- Sources autres que GitHub (GitLab, URL statique) — l'interface `Source` doit permettre de les ajouter plus tard.
- Intégration système (`/usr/share/applications`) : tout est par utilisateur.
- Sandboxing (firejail, etc.).

## Anti-objectifs (échec même si « ça marche »)

- Une entrée de menu dont `Exec` ne pointe pas vers l'AppImage installée.
- Un doublon après un second `add` ou un `update`.
- Une AppImage cassée/partielle après une mise à jour interrompue (l'ancienne doit rester intacte).
- Toucher à des `.desktop` que l'outil n'a pas créés ou adoptés explicitement.

## Contraintes

- NixOS. Le binfmt AppImage est actif sur la machine (`/proc/sys/fs/binfmt_misc/appimage_type_{1,2}`) : les AppImage s'exécutent directement.
- Go (choix de l'utilisateur). Pas de cgo, binaire statique.
- Dossiers existants à respecter : AppImages dans `~/AppImages/` (déjà utilisé).

## Approches considérées

**Langage** — Go vs Rust. Les deux donnent un binaire statique. Go retenu (choix de l'utilisateur, sur recommandation) : stdlib suffisante pour HTTP/JSON/fichiers, lecture squashfs via `github.com/CalebQ42/squashfs` (écrite pour les AppImage), écriture et compilation plus rapides. Rust (`backhand`, `reqwest`, `serde`) aurait été équivalent en résultat, plus de dépendances et plus lent à écrire.

**Mises à jour** — retenu : releases GitHub + téléchargement complet. La source est lue depuis l'info intégrée à l'AppImage (section ELF `.upd_info`, ex. SSH Pilot : `gh-releases-zsync|mfat|sshpilot|latest|sshpilot-*-linux-x86_64.AppImage.zsync`) ou déclarée par l'utilisateur quand elle manque (Emdash n'en a pas). Écartés : delta zsync (beaucoup plus complexe, seulement pour les AppImage qui le prévoient) ; déléguer à `appimageupdate` (alpha, ne couvre pas Emdash).

## Conception

### Emplacements (XDG, par utilisateur)

| Quoi | Où |
|---|---|
| AppImages | `~/AppImages/<id>.AppImage` (configurable : `GLX_APPS_DIR`) |
| Entrées de menu | `$XDG_DATA_HOME/applications/glx-<id>.desktop` |
| Icônes | `$XDG_DATA_HOME/icons/hicolor/<taille>/apps/glx-<id>.<png\|svg>` (`scalable` pour svg, sinon taille réelle de l'image, défaut `256x256`) |
| Registre | `$XDG_DATA_HOME/glx/state.json` |
| Cache/téléchargements | `$XDG_CACHE_HOME/glx/` |

Le préfixe `glx-` rend la propriété évidente et évite toute collision avec un `.desktop` installé autrement.

### Identifiant d'app (`id`)

Slug en minuscules (`[a-z0-9-]`) du `Name=` du `.desktop` interne (`SSH Pilot` → `ssh-pilot`, `Emdash` → `emdash`) ; à défaut, du nom de fichier sans extension. Surchargeable par `glx add --id`. Si l'`id` existe déjà dans le registre, `add` **remplace** l'installation (avec confirmation sauf `--yes`), jamais de suffixe `_1`.

### Registre (`state.json`)

```json
{
  "version": 1,
  "apps": {
    "emdash": {
      "name": "Emdash",
      "path": "/home/raly/AppImages/emdash.AppImage",
      "desktop": "/home/raly/.local/share/applications/glx-emdash.desktop",
      "icons": ["/home/raly/.local/share/icons/hicolor/256x256/apps/glx-emdash.png"],
      "version": "1.2.22",
      "sha256": "…",
      "installed_at": "2026-12-22T14:36:31Z",
      "source": {"type": "github", "repo": "owner/repo", "asset": "*-x86_64.AppImage", "origin": "user"}
    }
  }
}
```

`source.origin` = `embedded` (lu dans `.upd_info`) ou `user` (déclaré ; prioritaire). Écriture atomique (fichier temporaire + `rename`) et verrou (`flock` sur `state.json.lock`) pendant toute commande qui modifie.

### Lecture d'une AppImage (sans l'exécuter)

1. Vérifier la signature : ELF + octets 8–10 = `AI\x01` ou `AI\x02`.
2. Type 2 : offset du squashfs = fin de l'en-tête ELF = `e_shoff + e_shentsize * e_shnum`. Ouvrir avec `CalebQ42/squashfs` à cet offset.
3. Extraire : le `.desktop` à la racine, l'icône (`.DirIcon` en suivant le lien symbolique, sinon `<Icon>.png|.svg` à la racine), la section `.upd_info`.
4. **Repli** (type 1, payload DwarFS ou squashfs illisible) : exécuter `<appimage> --appimage-extract` dans un dossier temporaire, avec timeout, puis lire les mêmes fichiers. Signalé à l'écran.

### Génération du `.desktop`

Partir du `.desktop` interne et :

- Dans **chaque** ligne `Exec=` (section principale et `[Desktop Action …]`) : remplacer le programme (et un éventuel préfixe `env VAR=…`) par le chemin absolu de l'AppImage, en conservant les arguments (`--no-sandbox %U`). Quoter le chemin selon la spec Desktop Entry s'il contient des espaces.
- `TryExec=` = chemin de l'AppImage ; `Icon=glx-<id>`.
- Ajouter `X-Glx-Id=<id>`.
- Supprimer `X-AppImage-*` obsolètes sauf `X-AppImage-Version`.
- Si le binfmt AppImage n'est **pas** enregistré et que `appimage-run` est dans le `PATH` : préfixer `Exec` par `appimage-run`.

Puis lancer `update-desktop-database` et `gtk-update-icon-cache` sur les dossiers utilisateur s'ils existent (échec ignoré, sans bloquer).

Test d'acceptation : après `add`, `desktop-file-validate` passe et le premier mot de chaque `Exec` est le chemin de l'AppImage (ou `appimage-run`).

### Commandes

| Commande | Comportement |
|---|---|
| `glx add <fichier> [--id X] [--source github:owner/repo[#motif]] [--keep]` | Copie (ou déplace par défaut ; `--keep` = copier) dans `~/AppImages/<id>.AppImage`, `chmod +x`, intègre, enregistre. |
| `glx list [--json]` | Tableau : id, nom, version, source, mise à jour connue. Lit **uniquement** le registre. |
| `glx info <id>` | Tout le détail d'une entrée + vérifs (fichier présent, `.desktop` cohérent). |
| `glx remove <id> [--keep-file]` | Supprime AppImage, `.desktop`, icônes, entrée du registre. |
| `glx source <id> github:owner/repo[#motif]` / `glx source <id> --clear` | Déclare/retire la source de mise à jour. |
| `glx check [id…]` | Interroge les sources, affiche les versions disponibles. Ne télécharge rien. |
| `glx update [id…\|--all] [--yes]` | Pour chaque app avec une nouvelle version : télécharge, vérifie, remplace, réintègre. |
| `glx doctor [--fix]` | Diagnostique et (avec `--fix`) répare — voir ci-dessous. |

Sortie texte lisible par défaut, `--json` pour `list`, `info`, `check`. Codes de sortie : 0 ok, 1 erreur, 2 usage invalide ; `check` renvoie 0 même s'il y a des mises à jour.

### Mises à jour

- **Source GitHub** : `GET https://api.github.com/repos/<owner>/<repo>/releases/latest` (ou la release nommée si `.upd_info` ne dit pas `latest`). `GITHUB_TOKEN` utilisé s'il est défini (limite de débit).
- **Asset** : motif glob. Depuis `.upd_info` : le motif `.zsync` sans l'extension `.zsync`. Sinon motif utilisateur, sinon défaut : unique asset finissant par `.AppImage` et contenant `x86_64` (ou l'arch courante) ; plusieurs candidats → erreur demandant un `#motif`.
- **Version** : tag de la release, `v` initial retiré. Comparaison semver si les deux parsent, sinon égalité de chaîne (différent = mise à jour). Version installée = celle du registre (tag de la dernière install par glx, sinon `X-AppImage-Version`). Version installée inconnue → afficher « version inconnue » et proposer la dernière dans `update`.
- **Sans source** (ni `.upd_info` ni source déclarée) : `check`/`update` l'affichent « pas de source — `glx source <id> github:owner/repo` » et passent à la suivante.
- **Remplacement sûr** : télécharger vers `~/AppImages/.<id>.AppImage.part`, vérifier la signature AppImage et la taille annoncée, vérifier le sha256 si la release fournit un fichier de sommes, `chmod +x`, relire le `.desktop`/icône de la nouvelle version, puis `rename` atomique sur l'ancien fichier et réécriture du `.desktop`. Toute erreur avant le `rename` laisse l'ancienne version intacte et supprime le `.part`.

### `doctor` — reprise de l'existant

Détecte et, avec `--fix`, corrige :

1. **AppImage non gérées** dans `~/AppImages` (ex. `emdash.appimage`, `ssh_pilot.appimage`) → les adopter comme un `add` en place (renommage vers `<id>.AppImage`).
2. **`.desktop` orphelins/dupliqués** dans `$XDG_DATA_HOME/applications` : ceux dont `Icon=` ou `Exec=` référence `~/AppImages`, ou qui portent `X-AppImage-Name`, et qui ne sont pas `glx-*`. Avec `--fix` : supprimés (avec leurs icônes dans `~/AppImages/.icons/`) **après confirmation listant chaque fichier** — car ce sont des fichiers que glx n'a pas créés.
3. **Incohérences du registre** : AppImage manquante, `.desktop` manquant ou dont `Exec` ne pointe plus vers le bon chemin → régénérés.

Sur la machine actuelle, `glx doctor --fix` doit aboutir à : 2 apps gérées (`emdash`, `ssh-pilot`), 2 `.desktop` `glx-*` fonctionnels, les 5 anciens `.desktop` et `~/AppImages/.icons/` nettoyés.

### Structure du code (proposition)

```
cmd/glx/main.go          CLI (bibliothèque : spf13/cobra ou stdlib flag — au choix du builder)
internal/appimage/       signature, offset ELF, squashfs, .upd_info, repli --appimage-extract
internal/desktop/        parse/écriture Desktop Entry, réécriture Exec
internal/state/          registre, verrou, écriture atomique
internal/source/         interface Source{Latest(ctx) (Release, error)} + github
internal/integrate/      add/remove/réintégration (fichiers, icônes, caches)
internal/doctor/
shell.nix / default.nix  environnement de dev (nix-shell) + paquet buildGoModule (nix-build)
```

### Tests

- Unitaires : réécriture `Exec` (cas Gear Lever réels ci-dessus, actions, quoting), parsing `.upd_info`, slug d'`id`, comparaison de versions, sélection d'asset.
- Intégration : fixture AppImage minimale générée en test (runtime factice ELF + squashfs via `mksquashfs` du devShell) ; serveur HTTP local simulant l'API GitHub ; `HOME`/`XDG_*` pointés vers un dossier temporaire. Couvrir : add → list → update → remove, `add` deux fois (pas de doublon), update interrompu (ancienne version intacte), `doctor --fix` sur une copie de la situation actuelle.

## Laissé au builder

- Choix de la bibliothèque CLI (cobra ou `flag`), du parseur semver, du format exact des tableaux.
- Détail de la détection de taille d'icône.
- Messages et couleurs.

## Décisions prises par Claude (à valider)

- Nom `glx` (provisoire).
- `add` **déplace** le fichier par défaut (`--keep` pour copier).
- Préfixe `glx-` pour les `.desktop` et icônes ; icônes dans `hicolor` plutôt que `~/AppImages/.icons`.
- `remove` supprime définitivement (pas de corbeille).
- Repli `--appimage-extract` automatique (exécute le runtime de l'AppImage) quand la lecture directe échoue.
- `doctor --fix` supprime les anciens `.desktop` Gear Lever après confirmation explicite.
