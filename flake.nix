{
  description = "jj workspaces for parallel coding agents, and td task review";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

  outputs =
    { self, nixpkgs }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in
    {
      packages = forAllSystems (pkgs: {
        # nixpkgs' td is Treasure Data's CLI, not marcus/td, so td is left to
        # the user's PATH here. Consumers with a marcus/td package should call
        # package.nix themselves and pass it in.
        default = pkgs.callPackage ./package.nix { td = null; };
      });

      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = [
            pkgs.go
            pkgs.jujutsu
            pkgs.git
          ];
        };
      });
    };
}
