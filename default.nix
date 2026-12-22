# Paquet glx : `nix-build` → ./result/bin/glx
{ pkgs ? import <nixpkgs> { }, commit ? "unknown" }:

pkgs.buildGoModule {
  pname = "glx";
  version = "0.1.0";
  # Exclut le cache Go local (.go/) et les fichiers de travail (.superpowers/).
  src = pkgs.lib.cleanSourceWith {
    src = pkgs.lib.cleanSource ./.;
    filter = path: _type:
      !(builtins.elem (baseNameOf path) [ ".go" ".superpowers" "result" ]);
  };
  # À recalculer quand go.mod change : mettre pkgs.lib.fakeHash,
  # lancer nix-build, recopier le hash "got:".
  vendorHash = "sha256-eBjmHoPi+Gp8tAvljQLqzenU034/xzguZuWxdDIkEbY=";
  subPackages = [ "cmd/glx" ];
  env.CGO_ENABLED = 0;
  ldflags = [
    "-s" "-w" "-X main.commit=${commit}"
    # Rafraîchit le menu après chaque installation, même sans desktop-file-utils dans le PATH.
    "-X glx/internal/integrate.UpdateDesktopDatabase=${pkgs.desktop-file-utils}/bin/update-desktop-database"
  ];
  meta.mainProgram = "glx";
}
