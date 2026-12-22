# glx self-update — design court

*2026-12-22. Approuvé par l'utilisateur.*

**Intention.** Mettre à jour `glx` lui-même depuis le dépôt GitHub, sans retaper les commandes `nix profile`.

**Contraintes.** `glx update` est déjà pris (mise à jour des AppImage) → `glx self-update`. Sous NixOS le binaire est dans `/nix/store` (lecture seule) : il faut reconstruire et remplacer l'entrée du profil. Flakes/`nix-command` désactivés globalement → `--extra-experimental-features nix-command` à chaque appel `nix`.

**Approches.** (1) *Retenue* : clone git + `nix-build` + `nix profile remove/add`. (2) Binaires sur GitHub Releases : demande une CI et ne peut pas remplacer un binaire du store. (3) `nix-build <url d'archive>` : marche seulement sur dépôt public et ne donne pas le commit simplement.

**Comportement.**
1. Refuse (erreur claire) si `glx` ne tourne pas depuis `/nix/store/...-glx-*/bin/glx`.
2. Supprime puis recrée `$XDG_CACHE_HOME/glx/src` par `git clone --depth 1 --branch main <repo>`.
3. `git -C src rev-parse --short HEAD`. Égal au commit compilé dans le binaire → « glx est déjà à jour (<commit>) », fin.
4. `nix-build src --no-out-link --argstr commit <head>` → chemin du store. Échec → erreur, rien d'autre n'est touché.
5. `nix profile remove glx` puis `nix profile add <nouveau chemin>`. Si `add` échoue : `nix profile add <ancien chemin>` (rollback) et erreur.
6. Affiche « glx mis à jour : <ancien commit> → <nouveau commit> ».

Dépôt : `--repo <url>`, sinon `GLX_REPO`, sinon `https://github.com/Raly04/API.git`. Branche `main`. `glx version` affiche `glx <version> (<commit>)`. `default.nix` prend un argument `commit ? "unknown"` passé en `-X main.commit`.

**Laissé au builder.** Format exact des messages.
