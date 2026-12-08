{
  description = "DubDesk Studio — local-network dubbing studio hub";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
  };

  outputs = { nixpkgs, ... }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];
      forAllSystems = f:
        nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in
    {
      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = with pkgs; [
            go
            nodejs
            pnpm
            ffmpeg
            sqlite
            jq
            shellcheck
            shfmt
            sqlc
            golangci-lint
          ];

          shellHook = ''
            export CGO_ENABLED=0
            export DUBDESK_DATA_DIR="$PWD/.dubdesk-data"
            echo "DubDesk Studio devShell ready ($(ffmpeg -version | head -n1))"
            echo "Run: ./start.sh  |  ./start.sh --lan  |  ./start.sh --dev"
          '';
        };
      });
    };
}
