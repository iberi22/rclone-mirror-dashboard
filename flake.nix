{
  description = "rclone mirror dashboard — floating rclone mirror monitor";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" ];
      forAll = f: nixpkgs.lib.genAttrs systems (s: f nixpkgs.legacyPackages.${s});
    in {
      packages = forAll (pkgs: {
        default = pkgs.callPackage ./nix/package.nix { };
        rclone-mirror-dashboard = self.packages.${pkgs.system}.default;
      });

      homeManagerModules.default = import ./nix/module.nix;
      homeManagerModules.rclone-mirror = self.homeManagerModules.default;
    };
}
