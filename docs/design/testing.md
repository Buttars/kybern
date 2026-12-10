# Testing standard

Status: accepted 2026-12-09.

What Remit's tests must cover, how they reach external tools, and what they
deliberately leave out.

## Layers

- **Unit tests with fakes.** Each external tool is reached through a runner
  that tests replace. The fakes for the task backend, multiplexer, forge,
  harness and environment live in `internal/testrepo`.
- **Real jj and git.** jj isn't an adapter (ADR-0004), so tests drive the real
  jj and git against a temporary repo and bare remote. They never fake jj.
- **Contract suites.** Each adapter has one suite of the requests the core
  makes and the answers it relies on. It runs against the adapter's fake in
  every `go test`, and against the real tool with `-tags contract`. That is
  how a fake is kept honest: when the real tool changes, the contract run
  fails before the fake drifts. Once the adapter protocol exists, the same
  suite is what `remit adapter check` runs.

## Must be tested

- **Every command:** argument and flag parsing (flags anywhere), each refusal's
  text and `run:` or `decide:` line, and its exit code.
- **Every watchd handler:** its effect, and that re-running it after a crash
  at each side effect ends in the same place ([reliability.md](reliability.md)).
- **State:** reading, writing, listing with a corrupt record, and every
  migration ([versioning.md](versioning.md)).
- **Config:** loading and precedence across the layers, and every doctor
  finding ([config.md](config.md#validation)).
- **`--json` output**, because it is a stable interface.
- **Every adapter's fake**, through its contract suite.
- **Trust rules** ([trust.md](trust.md)): each refusal and filter has a test
  that it refuses or filters.
- **A fixed bug** gets a test that fails without the fix.

## Deliberately not tested

- What a harness or model does with a prompt. Tests check the prompt Remit
  sends and the command it starts, not the session's behaviour.
- Real GitHub, herdr, td or harnesses in CI. The contract run covers them,
  before a release.
- Help text wording and the human output format. Only `--json` is stable.
- The tools themselves: jj, gh, herdr, td, direnv and devenv are trusted to
  do what their contract suite says.

## Rules

- A test never reads or writes the user's real config, state or tools. It
  sets `REMIT_CONFIG_DIR` and the `XDG_*` directories to temporary ones, and
  isolates jj and git config the way `testrepo` does.
- The default `go test` needs no network and no tool beyond jj and git.
- No test is skipped by default. A test that needs a real tool other than jj
  and git sits behind `-tags contract`.

## Checks

Before a change merges, CI runs:

- `go vet ./...`
- `go test -race ./...`
- `nix build`, which runs the tests again in the package's check phase

The flake's `checks` output holds the same, so `nix flake check` runs it
locally. Before a release, the contract suites run against the real tools
with `go test -tags contract ./...`.

## From today

| Today                                                              | Becomes                                      |
| ------------------------------------------------------------------ | -------------------------------------------- |
| `cmd/ai-ws` tests one usage error; `cmd/td-review` has none        | every command tested                         |
| `internal/herdr`, `internal/td` and `internal/state` have no tests | tested; herdr and td through contract suites |
| Fakes encode assumed CLI shapes, unchecked                         | contract suites, run against real tools      |
| watchd handlers tested once, never re-run after a crash            | crash-and-rerun tests per handler            |
| CI runs `go test ./...` only; no flake `checks`                    | vet, race, `nix build`; flake `checks`       |
