# Paquet glx : `nix-build` → ./result/bin/glx
{ pkgs ? import <nixpkgs> { } }:

pkgs.buildGoModule {
  pname = "glx";
  version = "0.1.0";
  src = pkgs.lib.cleanSource ./.;
  # Passer à un hash réel dès qu'il y a des dépendances dans go.mod
  # (mettre pkgs.lib.fakeHash, lancer nix-build, recopier le hash affiché).
  vendorHash = null;
  subPackages = [ "cmd/glx" ];
  env.CGO_ENABLED = 0;
  ldflags = [ "-s" "-w" ];
  meta.mainProgram = "glx";
}
