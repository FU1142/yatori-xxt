{
  description = "yatori-xxt Linux server";
  inputs.nixpkgs.url = "github:NixOS/nixpkgs/master";

  outputs =
    { self, nixpkgs }:
    let
      eachLinux = nixpkgs.lib.genAttrs [
        "x86_64-linux"
        "aarch64-linux"
      ];
    in
    {
      packages = eachLinux (system: {
        default =
          let
            pkgs = nixpkgs.legacyPackages.${system};
          in
          pkgs.buildGo127Module {
            pname = "yatori-xxt";
            version = "unstable";
            src = ./.;
            vendorHash = "sha256-93ObW1QE93emfRF/j6m+aw1vsDqsKPVY3FZfMFkUb7o=";
            subPackages = [ "." ];
            nativeBuildInputs = [ pkgs.makeWrapper ];
            postPatch = ''
              substituteInPlace main.go --replace-fail 'os.Executable()' 'os.Getwd()' --replace-fail 'filepath.Dir(exe)' 'filepath.Clean(exe)'
            '';
            postFixup = ''
              wrapProgram "$out/bin/yatori-xxt" \
                --prefix LD_LIBRARY_PATH : "${pkgs.lib.makeLibraryPath [ pkgs.stdenv.cc.cc.lib ]}" \
                --run 'data="''${XDG_DATA_HOME:-$HOME/.local/share}/yatori-xxt"; mkdir -p -m 700 "$data" && cd "$data" || exit 1'
            '';
            meta.mainProgram = "yatori-xxt";
          };
      });
      formatter = eachLinux (system: nixpkgs.legacyPackages.${system}.nixfmt);
      checks = eachLinux (system: {
        build = self.packages.${system}.default;
      });
      devShells = eachLinux (
        system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
        in
        {
          default = pkgs.mkShell { packages = [ pkgs.go_1_27 ]; };
        }
      );
    };
}
