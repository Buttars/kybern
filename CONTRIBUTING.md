# Contributing to Remit

Remit is built for one user for now (ARCHITECTURE.md Purpose), so changes are
proposed to and decided by the maintainer. Agents and people follow the same
process; the rules for doing the work are in [AGENTS.md](AGENTS.md).

## Feature freeze

Feature work is frozen while Remit is being defined. Allowed meanwhile:

- bug fixes;
- docs;
- the cuts, merges and redesigns recorded in [FEATURES.md](FEATURES.md).

Open feature tasks are on hold and no new ones are written. The freeze ends
when the roadmap in [ARCHITECTURE.md](ARCHITECTURE.md) has been rebuilt from
FEATURES.md and the designs in `docs/design/`, and every roadmap task traces to
a feature, design or standard. That step removes this section.

## Proposing a change

1. **Open a GitHub issue.** Features and bugs are tracked as issues on this
   repo, using the feature or bug template.
2. **Pass the feature gate.** A new feature, or a change to how an existing
   one behaves, needs an entry in FEATURES.md that names the goal or principle
   it serves before any work on it starts. A feature that serves no goal is
   cut. A bug fix needs no entry.
3. **Write the decision down where it belongs.** A new term goes in
   CONTEXT.md, a decision that meets the ADR bar in `docs/adr/` (see
   AGENTS.md).
4. **Break the work into td tasks.** Each task that serves the issue carries
   the label `issue:<number>`. td holds only the steps agents take; the issue
   stays the public record.

## Landing a change

1. Work in a jj workspace on a bookmark, one logical change per commit
   (AGENTS.md Commits).
2. Run the tests for what you changed, and the full suite before asking for
   review:

   ```sh
   nix develop --command go test ./...
   ```

3. Add a line to [CHANGELOG.md](CHANGELOG.md) under `## Unreleased` for
   anything a user would notice.
4. Open a PR against `master`. CI runs the full suite. The commit that
   resolves an issue says `Fixes #<number>` in its body.
