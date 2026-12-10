# Adapter protocol

Status: accepted 2026-12-09. Protocol version 1.

How Remit talks to an adapter: the program that reaches one seam's external
tool (ARCHITECTURE.md: Seams, Adapters). Every adapter speaks this protocol,
including the ones Remit ships (ADR-0004). Why adapters are one-shot programs
is recorded in ADR-0007.

The protocol is a stable interface ([versioning.md](design/versioning.md)).

## Adapters

An adapter is an executable file. Its file name is its name, the one config
selects in `adapters.SEAM` ([config.md](design/config.md#keys)). It serves
exactly one seam, which it names in the handshake.

Remit looks for adapters in two directories, in order:

1. `$XDG_CONFIG_HOME/remit/adapters/`: the user's. Installing a file here
   registers it.
2. `lib/remit/adapters/` beside the `remit` binary's install prefix: the ones
   Remit ships. A package manager writes these, so they live outside the
   user's directory, which may be read-only under Nix.

A user's adapter with the same name as a shipped one is used instead of it,
and `remit doctor` reports the override.

Any language works. A bash script that reads stdin with `jq` is a complete
adapter.

## Invocation

Remit runs the adapter with no arguments, writes one request to its stdin and
closes it, then reads one response from its stdout.

- **Directory.** The working directory is the request's `context.dir`.
- **Environment.** The adapter inherits Remit's environment, so it reaches the
  tools on `PATH` and the context variables they read
  ([config.md](design/config.md#context-not-config)). Remit adds nothing to
  it; everything Remit means to say is in the request.
- **stdout** carries exactly one JSON object, the response. Nothing else may
  be written there.
- **stderr** is free text. Remit writes it to `remit.log` with the adapter's
  name and the operation, and shows its last lines when the call fails. It is
  never parsed.
- **Exit code.** An adapter exits 0 whenever it wrote a response, including an
  error response. A non-zero exit, or stdout that isn't one JSON object, is an
  adapter failure: Remit reports
  `remit: adapter NAME failed on OP: exit N`, followed by stderr's last lines.
- **Timeout.** Remit kills an adapter that hasn't exited after 120 seconds and
  reports it as an adapter failure. `watch` is the one exception (see
  [Watch](#watch)).
- **Concurrency.** Remit may run several requests to the same adapter at once,
  from different commands and from watchd. An adapter keeps no state between
  runs that it doesn't store in its own tool.

## Request

```json
{
  "protocol": 1,
  "op": "show",
  "args": { "id": "td-1a2b3c" },
  "context": {
    "remit": "0.4.0",
    "dir": "/home/me/Projects/kybern",
    "repo": { "name": "kybern", "path": "/home/me/Projects/kybern" },
    "settings": { "workspace": "agents" }
  }
}
```

| Field              | Meaning                                                                                                                                                              |
| ------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `protocol`         | the version this request is written in, agreed in the handshake                                                                                                      |
| `op`               | the operation. Operation names are the seam's own; the seam is implied by the adapter                                                                                |
| `args`             | the operation's arguments, an object. `{}` when it takes none                                                                                                        |
| `context.remit`    | Remit's version, for the adapter's own messages                                                                                                                      |
| `context.dir`      | the working directory: the workspace when the operation is about one, otherwise the repo                                                                             |
| `context.repo`     | the registered repo the request is for: its short name and path. Absent when the request belongs to no repo, such as the handshake or a global `remit adapter check` |
| `context.settings` | the adapter's own settings (`adapter.NAME.*`), resolved for `context.repo` across the config layers. `{}` when none are set                                          |

## Response

A response is an object with exactly one of `result` or `error`.

```json
{ "result": { "task": { "id": "td-1a2b3c", "title": "…" } } }
```

```json
{
  "error": {
    "code": "unavailable",
    "message": "herdr isn't running",
    "run": "herdr"
  }
}
```

`result` is the operation's result, an object, `{}` for an operation that
returns nothing.

`error` carries:

| Field     | Meaning                                                                                                     |
| --------- | ----------------------------------------------------------------------------------------------------------- |
| `code`    | one of the codes below                                                                                      |
| `message` | what went wrong, in a sentence a user can act on. Remit shows it prefixed with the adapter's name           |
| `run`     | optional: the command that fixes it. Remit shows it as the refusal's `run:` line                           |
| `decide`  | optional: the decision the user has to make, when no command fixes it. Shown as `decide:` instead of `run:` |

| Code          | Meaning                                                                                  | Remit                                                         |
| ------------- | ---------------------------------------------------------------------------------------- | ------------------------------------------------------------- |
| `unsupported` | the adapter doesn't implement this operation                                             | refuses the feature, naming the adapter and the operation     |
| `invalid`     | the arguments are wrong for this adapter, such as an unknown status                      | an error; a bug in Remit or the adapter                       |
| `not_found`   | the thing named in `args` doesn't exist: a task, tab or PR                               | per operation; for example a missing tab is a session gone    |
| `refused`     | the tool refused the change, such as a transition its workflow forbids                   | a refusal, passing on `message` and `run` or `decide`         |
| `unavailable` | the tool can't be reached: not installed, not running, not signed in                     | an error; `remit doctor` reports it; watchd retries next loop |
| `failed`      | anything else                                                                            | an error, logged with stderr                                  |

Remit never retries a request on its own except through watchd's next loop.

### Compatibility rules

- An adapter ignores request fields it doesn't know. Remit ignores response
  fields it doesn't know.
- An operation an adapter doesn't implement answers `unsupported`. It never
  exits non-zero for an unknown `op`.
- Optional fields may be left out of a response. A field the operation lists
  as required may not.

## Handshake

The handshake is the first request Remit sends an adapter. Its shape never
changes, whatever the protocol version, so any Remit can read any adapter's
answer.

```json
{
  "protocol": 1,
  "op": "handshake",
  "args": { "supported": [1] },
  "context": { "remit": "0.4.0", "dir": "/home/me", "settings": {} }
}
```

`args.supported` lists the versions this Remit speaks, oldest first. The
adapter answers with the one version it will speak:

```json
{
  "result": {
    "protocol": 1,
    "seam": "multiplexer",
    "capabilities": ["status", "focus", "screen", "notify", "watch"],
    "settings": {
      "workspace": {
        "type": "string",
        "description": "the herdr workspace new tabs open in"
      }
    }
  }
}
```

| Field          | Meaning                                                                                                                       |
| -------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| `protocol`     | the version the adapter speaks. If it speaks several, it picks the newest one in `args.supported`                            |
| `seam`         | `tasks`, `multiplexer`, `forge`, `harness` or `environment`                                                                   |
| `capabilities` | the optional capabilities it supports, from its seam's list below. Names it doesn't list are absent                          |
| `settings`     | the keys it reads from `adapter.NAME.*`, each with `type` (`string`, `bool`, `int`, `duration`, `list`, `table`) and `description` |

Remit uses the handshake to:

- refuse an adapter whose version it doesn't support (below);
- refuse an adapter whose `seam` isn't the one config selected it for;
- check config: `remit doctor` reports a key under `adapter.NAME` the adapter
  doesn't declare, or one of the wrong type;
- decide, per feature, whether it runs, degrades or refuses
  ([Capabilities](#capabilities)).

A Remit process sends the handshake once per adapter and keeps the answer.
watchd sends it again whenever the adapter's file changes, so replacing an
adapter needs no restart.

### Protocol version

The version is an integer, starting at 1. Remit supports the current version
and the one before it.

- An adapter that answers a version Remit doesn't support is refused, naming
  the adapter and both versions:

  ```
  remit: adapter herdr speaks protocol 3; this remit speaks 1 and 2
    decide: update remit, or install a herdr adapter for protocol 2
  ```

- A new capability, a new operation or a new optional field doesn't change the
  version. The compatibility rules above keep both sides working.
- A change to an existing request or response does: a field renamed, removed,
  retyped or made required, or a value given a new meaning.
- Every request after the handshake carries the agreed version in `protocol`.
  An adapter that speaks two versions reads it to know which shapes to use.

## Capabilities

Each seam has operations every adapter of that seam implements, and optional
capabilities, each a group of operations or fields. A feature that needs a
missing capability either degrades in the way listed, or refuses and names the
adapter and the capability. `remit doctor` lists every feature that degrades
or refuses with the active adapters.

Two capabilities exist on every seam:

| Capability | Operation                                   | Without it                                                   |
| ---------- | ------------------------------------------- | ------------------------------------------------------------ |
| `doctor`   | `doctor` → `{findings: [Finding]}`          | `remit doctor` reports only what the handshake shows         |
| `watch`    | `watch`, see [Watch](#watch)                | watchd polls the adapter on its intervals                    |

A `Finding` is `{subject, problem, run?, decide?}`, the same shape as one of
`remit doctor`'s own ([cli.md](design/cli.md#operate)). The td adapter uses it
to report td hooks that don't point at Remit
([config.md](design/config.md#td-hooks)).

Field types below: `string`, `bool`, `int`, `[T]` for a list, `T?` for an
optional field, and `time`, an RFC 3339 string.

## Task backend (`tasks`)

The task backend holds tasks, their status, labels, dependencies, comments
and the records sessions write. Remit's agent-facing commands (`remit task …`)
and watchd reach it only through these operations.

A `Task`:

| Field         | Type      | Meaning                                                                      |
| ------------- | --------- | ---------------------------------------------------------------------------- |
| `id`          | string    |                                                                              |
| `title`       | string    |                                                                              |
| `type`        | string    | `task` or `epic`. Other types the backend has are reported as `task`         |
| `status`      | string    | `open`, `in_progress`, `blocked`, `in_review`, `validating` or `closed`     |
| `labels`      | [string]  |                                                                              |
| `description` | string    | the goal                                                                     |
| `acceptance`  | string    | the acceptance criteria, `""` when none                                      |
| `priority`    | int       | 0 is highest                                                                 |
| `parent`      | string?   | the epic it belongs to                                                       |
| `depends_on`  | [string]  | the IDs of the tasks it depends on                                           |
| `defer_until` | string?   | a local `YYYY-MM-DD` date                                                    |
| `created_at`  | time      |                                                                              |
| `updated_at`  | time      |                                                                              |

`show` adds `comments` (`[{text, author?, created_at}]`), `logs`
(`[{text, kind, created_at}]`, `kind` one of `progress`, `decision`,
`blocker`) and `handoff`, the latest handoff record or absent.

### Operations

| Operation  | Args                                                                                                      | Result         | Does                                                                                |
| ---------- | --------------------------------------------------------------------------------------------------------- | -------------- | ----------------------------------------------------------------------------------- |
| `list`     | `status: [string]?`, `label: string?`, `closed: bool?`                                                    | `{tasks}`      | tasks matching every filter given. Closed tasks only with `closed: true`            |
| `show`     | `id`                                                                                                      | `{task}`       | one task with its comments, logs and latest handoff                                 |
| `create`   | `title`, `description`, `acceptance?`, `type?`, `parent?`, `depends_on: [string]?`, `labels: [string]?` | `{id}`         | a new open task                                                                     |
| `label`    | `id`, `add: [string]?`, `remove: [string]?`                                                              | `{}`           | adding a present label or removing an absent one is not an error                    |
| `comment`  | `id`, `text`                                                                                              | `{}`           |                                                                                     |
| `log`      | `id`, `text`, `kind`                                                                                      | `{}`           |                                                                                     |
| `handoff`  | `id`, `done`, `remaining`, `decisions`, `uncertain`, `verified`, `unverified`, each `[string]`          | `{}`           | records a handoff                                                                   |
| `start`    | `id`                                                                                                      | `{}`           | to `in_progress`                                                                    |
| `review`   | `id`                                                                                                      | `{}`           | to `in_review`                                                                      |
| `block`    | `id`, `reason`                                                                                            | `{}`           | to `blocked`, with the reason recorded where the user sees it                       |
| `unblock`  | `id`                                                                                                      | `{}`           | `blocked` to `open`                                                                 |
| `reject`   | `id`, `reason`                                                                                            | `{}`           | `in_review` or `validating` to `open`, with the reason recorded as a rejection      |
| `approve`  | `id`, `reason?`                                                                                           | `{}`           | to `closed`                                                                         |

Remit enforces the rules on who may do what (trust.md): a session acts only on
its own task, a review needs a handoff with verification, and no session
approves. The adapter doesn't repeat them. A backend whose own workflow forbids
a transition answers `refused`.

### Capabilities

| Capability   | Adds                                                  | Without it                                                                                     |
| ------------ | ----------------------------------------------------- | ---------------------------------------------------------------------------------------------- |
| `validating` | `validating` as a status, set with `validate {id}`    | Validating is `in_review` plus the `validating` label (ADR-0005); the adapter never reports it |
| `defer`      | `defer_until` in tasks                                | no task is deferred; pickup ignores deferral                                                   |
| `epics`      | `type: epic` and `parent`                             | epic validation and the plan default for epics refuse, naming the capability                   |
| `doctor`     |                                                       |                                                                                                |
| `watch`      | events `task.changed {id}`                            |                                                                                                |

## Multiplexer (`multiplexer`)

The multiplexer runs each session in its agent tab. A tab is found by its
label, which Remit makes unique (`remit · <repo>/<bookmark>`,
[state.md](design/state.md#marks-in-other-tools)).

A `Tab` is `{id, label, session?}`. `session`, present with the `status`
capability, is `{state}`, one of `working`, `idle` (waiting for input) or
`exited`.

### Operations

| Operation | Args                                                                       | Result     | Does                                                                                                          |
| --------- | -------------------------------------------------------------------------- | ---------- | ------------------------------------------------------------------------------------------------------------- |
| `open`    | `label`, `dir`, `argv: [string]`, `env: {string: string}`, `focus: bool` | `{tab}`    | opens a tab in `dir` running `argv` with `env` added. A tool that takes a command line quotes every part (trust.md) |
| `list`    |                                                                            | `{tabs}`   | every tab the adapter can see, Remit's or not                                                                |
| `send`    | `tab`, `text`                                                              | `{}`       | types `text` into the session as one message and submits it                                                  |
| `close`   | `tab`                                                                      | `{}`       | closing a tab that is already gone is not an error                                                           |

A tab missing from `list` is a session gone: Remit blocks its task and never
reopens it (ARCHITECTURE.md Principles).

### Capabilities

| Capability | Adds                                                     | Without it                                                                                          |
| ---------- | -------------------------------------------------------- | --------------------------------------------------------------------------------------------------- |
| `status`   | `session` in `list`                                      | a session counts as idle at every check, so a queued message may arrive mid-turn                    |
| `focus`    | `focus {tab}`                                            | `remit session go` and `remit run` without `--no-focus` print the tab's label instead of focusing it |
| `screen`   | `screen {tab}` → `{text}`                                | `remit session screen` refuses, naming the capability                                               |
| `notify`   | `notify {title, body, urgent: bool}`                     | notifications go to stderr and `remit.log` only                                                     |
| `doctor`   |                                                          |                                                                                                     |
| `watch`    | events `tab.closed {tab}`, `session.changed {tab, state}` |                                                                                                    |

## Forge (`forge`)

The forge holds the PRs bookmarks land through, their reviews and checks.

A `PR`:

| Field      | Type        | Meaning                                                                                                                |
| ---------- | ----------- | ---------------------------------------------------------------------------------------------------------------------- |
| `number`   | int         |                                                                                                                        |
| `url`      | string      |                                                                                                                        |
| `state`    | string      | `open`, `merged` or `closed`                                                                                           |
| `head`     | string      | the head commit's ID                                                                                                   |
| `comments` | [Comment]?  | with `reviews`: every review, PR comment and line comment, oldest first                                               |
| `checks`   | [Check]?    | with `checks`: the head's checks                                                                                       |

A `Comment` is `{author, body, created_at, trusted: bool, own: bool, kind,
path?, line?}`. `kind` is `review`, `comment` or `line`; a review also carries
`verdict` (`approved`, `changes_requested`, `commented`). `trusted` applies the
trust rule for the forge: the author has write access, or is listed in the
adapter's trusted authors ([trust.md](design/trust.md#only-collaborators-reach-a-session-through-the-forge)).
`own` is true when the account the repo is handled as wrote it. Remit relays a
comment only when it is `trusted`, and skips it as its own only when it is
`own` and ends in the agent marker.

A `Check` is `{name, state}`, `state` one of `pending`, `success`, `failure`
or `skipped`.

### Operations

| Operation | Args | Result      | Does                                                                                    |
| --------- | ---- | ----------- | --------------------------------------------------------------------------------------- |
| `account` |      | `{login}`   | the account the repo is handled as: the `remit doctor` header, and the meaning of `own` |

### Capabilities

| Capability | Adds                                                                                                                                                         | Without it                                                                                    |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------- |
| `prs`      | `find {branch, head}` → `{pr?}`: an open PR for `branch` whatever its head, or a merged or closed one whose head is `head`; `create {branch, base, title, body}` → `{pr}`; `view {number}` → `{pr}` | `land = pr` refuses, naming the capability; push mode still lands                             |
| `reviews`  | `comments` in `view`                                                                                                                                         | PR reviews and comments aren't relayed; the PR link is in the session's message               |
| `checks`   | `checks` in `view`                                                                                                                                           | failing checks aren't relayed                                                                 |
| `reply`    | `reply {number, body}`, posted as the repo's account                                                                                                         | `remit task reply` refuses, naming the capability                                             |
| `doctor`   |                                                                                                                                                              |                                                                                               |
| `watch`    | events `pr.changed {number}`                                                                                                                                 |                                                                                               |

Remit adds the agent marker to a reply's body; the adapter posts it as given.
Pushing and deleting the branch is jj's work in the core, not the forge's.

## Agent harness (`harness`)

The harness is the program a session runs in. The adapter doesn't start the
session: it returns the command, and the multiplexer runs it in the tab.

### Operations

| Operation  | Args                                         | Result                                     | Does                                                                                                                                |
| ---------- | -------------------------------------------- | ------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------- |
| `agents`   |                                              | `{agents: [string]}`                       | the agents configured for this harness. A task naming any other one isn't specified (CONTEXT.md)                                    |
| `command`  | `agent`, `task`, `dir`                       | `{argv, env, session?}`                    | the command that starts a session in `agent`. `session` is its ID when known before it starts |
| `contract` | `text`, `version`                            | `{installed: [string]}`                    | installs the agent contract in the form the harness reads; returns the paths it wrote                                               |

Remit adds `REMIT_TASK` to `env` itself, and sends the opening or restart
prompt through the multiplexer's `send` once the session is running. A harness
whose session ID is only known once the session exists has its command record
the ID through a `remit internal` entry point, as opencode's `session-exec`
does today. Those entry points are plumbing and change with Remit
([cli.md](design/cli.md#plumbing-remit-internal)).

### Capabilities

| Capability | Adds                                                                               | Without it                                                       |
| ---------- | ---------------------------------------------------------------------------------- | ---------------------------------------------------------------- |
| `resume`   | `resume {agent, task, dir, session}` → `{argv, env}`: reopens the recorded session | a restart starts a fresh session, and the restart prompt says so |
| `doctor`   |                                                                                            |                                                                  |

The harness seam has no `watch`: a session's state is the multiplexer's.

## Environment trust (`environment`)

Environment adapters let a new workspace's dev shell load without a prompt.
Config may select several, and every one runs
([config.md](design/config.md#schema)).

### Operations

| Operation | Args  | Result               | Does                                                                                                   |
| --------- | ----- | -------------------- | ------------------------------------------------------------------------------------------------------ |
| `files`   |       | `{files: [string]}`  | the paths, relative to a workspace, that `allow` would trust. Remit compares them with `trunk()`       |
| `allow`   | `dir` | `{}`                 | trusts the dev shell in `dir`. A workspace with none of the files present answers `{}`                 |

Remit calls `allow` only when every path `files` names matches `trunk()`
([trust.md](design/trust.md#the-dev-shell-loads-only-from-reviewed-files)).
The adapter doesn't compare them.

### Capabilities

`doctor` only.

## Watch

The `watch` capability lets an adapter whose tool can push events replace
polling. It is the one request that doesn't end with one response.

```json
{ "protocol": 1, "op": "watch", "args": {}, "context": { "…": "…" } }
```

The adapter keeps running and writes one JSON object per line to stdout:

```json
{"ready": true}
{"event": "task.changed", "data": {"id": "td-1a2b3c"}, "at": "2026-12-09T22:22:00Z"}
```

- **Ready.** The first line is `{"ready": true}` once the adapter is
  listening, or an error response like any other request's, after which it
  exits.
- **Events say what changed, not what it is now.** watchd answers an event by
  reading the subject through the seam's ordinary operations, so an event and
  a poll lead to the same handler. Duplicate or out-of-order events are
  harmless, because handlers are idempotent
  ([reliability.md](design/reliability.md#rules)).
- **Unknown events are ignored.** Adding an event type is a new optional
  field, not a version change.
- **No timeout.** watchd keeps one `watch` running per adapter and repo, and
  ends it with SIGTERM when it stops or the adapter's file changes.
- **Falling back.** When the stream exits, writes a line that isn't JSON, or
  isn't ready within 120 seconds, watchd logs it, polls the adapter on its
  interval, and starts the stream again on the next loop. It polls once each
  time a stream becomes ready, because events before then were never seen.

## Checking an adapter

`remit adapter check NAME` runs the handshake, then every operation the seam
requires and every operation of each declared capability, and fails on any
that answers outside this document: a missing required field, a wrong type, an
unknown error code, a non-zero exit after a response. It runs the same
contract suite the core's tests run against each adapter's fake
([testing.md](design/testing.md#layers)).

## From today

- No adapter speaks this protocol. The task backend, multiplexer and forge are
  Go packages in the core (`internal/td`, `internal/herdr`, `internal/gh`), the
  harness and environment live in `internal/ws`, and roadmap phase C moves
  each one out.
- There is no adapter directory, handshake or `remit adapter` group. The
  adapter runner (phase B) builds them.
