{
  lib,
  buildGoModule,
  makeWrapper,
  jujutsu,
  git,
  gh,
  herdr,
  td,
  diffnav,
  fzf,
}:

# ai-ws (jj workspaces per agent, landing, PR follow-up) and td-review (td
# tasks to bookmarks). Stdlib-only Go, so there is no vendorHash to maintain.
buildGoModule {
  pname = "ai-ws";
  version = "0.1.0";
  src = ./.;
  vendorHash = null;

  nativeBuildInputs = [ makeWrapper ];
  # The landing tests drive real jj and git against a local bare remote.
  nativeCheckInputs = [
    jujutsu
    git
  ];

  postInstall = ''
    for bin in $out/bin/*; do
      wrapProgram "$bin" --prefix PATH : ${
        lib.makeBinPath (
          lib.remove null [
            jujutsu
            git
            gh
            herdr
            td
            diffnav
            fzf
          ]
        )
      }
    done
  '';

  meta = {
    description = "jj workspaces for parallel coding agents, and td task review";
    mainProgram = "ai-ws";
  };
}
