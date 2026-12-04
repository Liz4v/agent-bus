{
  description = "agent-bus: cross-host 1-to-1 messaging between Claude Code sessions";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.05";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" ];
      forAll = f: nixpkgs.lib.genAttrs systems (s: f nixpkgs.legacyPackages.${s});

      # The build version, the same formula as the justfile's `version` (see
      # VERSION): vX.Y.Z on a clean release commit, vX.Y.Z+dev.<rev7> on any
      # other clean commit, ".dirty" appended for a dirty tree, and dev when
      # the flake has no git information. A flake sees only tracked files, so
      # VERSION must be `git add`ed before any evaluation.
      base = nixpkgs.lib.trim (builtins.readFile ./VERSION);
      rev =
        if self ? rev then self.rev
        else if self ? dirtyRev then nixpkgs.lib.removeSuffix "-dirty" self.dirtyRev
        else null;
      rev7 = builtins.substring 0 7 rev;
      dirty = !(self ? rev);
      tail =
        if nixpkgs.lib.hasSuffix "+dev" base then ".${rev7}${if dirty then ".dirty" else ""}"
        else if dirty then "+${rev7}.dirty"
        else "";
      version = if rev == null then "dev" else "v${base}${tail}";
    in
    {
      # One binary: broker, shim, wait, hook, hermes-wake. Pure Go (no cgo),
      # matching the justfile's CGO_ENABLED=0 builds.
      packages = forAll (pkgs: rec {
        agent-bus = pkgs.buildGoModule {
          pname = "agent-bus";
          inherit version;
          src = self;
          vendorHash = "sha256-akUbuvNkSDQV0QJMClY5TKP7ir88d843xsGA3VDBipA=";
          env.CGO_ENABLED = "0";
          subPackages = [ "cmd/agent-bus" ];
          ldflags = [ "-s" "-w" "-X main.version=${version}" ];
          meta.mainProgram = "agent-bus";
        };
        default = agent-bus;
      });
    };
}
