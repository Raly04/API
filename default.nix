# Paquet glx : `nix-build` → ./result/bin/glx
{ pkgs ? import <nixpkgs> { } }:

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
  vendorHash = "sha256-1QiqPYRYDQLn8+HcAlhqK0jTtbZOCjgSngmWwjkpTNg=";
  subPackages = [ "cmd/glx" ];
  env.CGO_ENABLED = 0;
  ldflags = [ "-s" "-w" ];
  meta.mainProgram = "glx";
}
