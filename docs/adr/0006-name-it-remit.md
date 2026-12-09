---
status: accepted
---

# Name the project Remit

The project is called Remit, and its CLI `remit`. A remit is the scope of work
handed to someone to carry out, which is what a specified task gives a session.

We dropped Kybern because Tresnanda/kybern, an active MIT project, is a
coding-agent orchestrator that already ships a `kybern` CLI and keeps its data
in `~/.kybern`. Same domain, same binary name and same state path would make
both tools hard to find and unsafe to install side by side.

Before choosing, we checked repositories with the exact name on GitHub and
packages in nixpkgs. The repos named remit are unrelated libraries, and
nixpkgs ships no `remit` binary. We did not run a trademark search.

## Consequences

The docs say Remit from now on. The CLI, config and state paths
(`~/.config/ai-ws`, `ai-ws.*` jj keys), the Go module path and the GitHub repo
keep their current names until the roadmap's rename step, which keeps `ai-ws`
as an alias for one release.

## Revisit when

Revisit if a `remit` binary or an agent tool of that name appears in nixpkgs or
another common package set before the rename ships.
