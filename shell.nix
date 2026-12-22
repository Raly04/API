# Environnement de développement glx : `nix-shell`
{ pkgs ? import <nixpkgs> { } }:

pkgs.mkShell {
  packages = with pkgs; [
    go
    gopls              # LSP pour l'éditeur
    gotools            # goimports, etc.
    golangci-lint
    delve              # débogueur
    squashfsTools      # mksquashfs : fixtures AppImage pour les tests
    desktop-file-utils # desktop-file-validate, update-desktop-database
    appimage-run       # tester le repli sans binfmt
  ];

  shellHook = ''
    export GOPATH="$PWD/.go"
    export GOCACHE="$PWD/.go/cache"
    export PATH="$GOPATH/bin:$PATH"
    export CGO_ENABLED=0
  '';
}
