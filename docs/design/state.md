# State design

Status: accepted 2026-12-09.

State is everything Remit records that isn't config. That covers records in
Remit's own state directory and the marks it leaves in other tools. This
document lists each item with its writer, readers and lifetime, and the
component that owns it. The owner is the only writer of its schema, and it
deletes the item when the item's lifetime ends.

## Rules

- **Keyed by registered repo.** Every record that belongs to a repo lives
  under its short name ([config.md](config.md#keys)), never the directory's
  basename, so two repos with the same directory name can't collide.
- **Every record ends.** Each one is tied to a bookmark, a task or a process,
  and is deleted when that ends: the bookmark's workspace is removed, the task
  closes, or the process exits. Nothing is kept forever.
- **Prune collects what was missed.** A record whose repo isn't registered,
  whose bookmark is gone or whose task is closed is an orphan. `remit prune`,
  and watchd's automatic prune, delete orphans. `remit doctor` reports them
  when automatic prune is off.
- **One record, one file.** Records are JSON files written to a temporary
  file and renamed, so a reader never sees half a record. Records that more
  than one process changes are changed under a lock.
- **Caches aren't state.** Anything that can be looked up again lives under
  `$XDG_CACHE_HOME/remit/`, and deleting it is always safe.

Paths below are relative to `$XDG_STATE_HOME/remit/` (by default
`~/.local/state/remit/`). `<repo>` is the short name, `<bookmark>` the bookmark
name and `<task>` the task ID.

## Remit's records

| Record                                | Holds                                                                                                            | Owner       | Written by                                                                 | Read by                           | Lifetime                                                                                           |
| ------------------------------------- | ---------------------------------------------------------------------------------------------------------------- | ----------- | -------------------------------------------------------------------------- | --------------------------------- | -------------------------------------------------------------------------------------------------- |
| `lands/<repo>/<bookmark>.json`        | a landing queued by approval                                                                                     | landing     | the close hook (`remit approve`, td approve)                               | watchd                            | until watchd lands it, queues it behind a parent, or refuses it                                    |
| `waiting/<repo>/<bookmark>.json`      | the bookmarks below that it waits for, and the base after a squash merge                                         | landing     | landing; a parent's landing updates the base                               | landing, when a parent lands      | until it lands or its workspace is removed                                                         |
| `landed/<repo>/<bookmark>.json`       | that the bookmark was pushed to trunk, so a repeated landing does nothing                                        | landing     | landing (push mode, merge handling)                                        | landing, status                   | until its workspace is removed. Today it is kept forever                                           |
| `prs/<repo>/<bookmark>.json`          | a followed PR: number, URL, head, account, the review activity, failing head and conflict head relayed           | landing     | landing (PR mode), prune (adopts an open PR)                               | watchd's PR follow, status, prune | until the PR merges or closes and its handling is done                                             |
| `sessions/<repo>/<task>.json`         | the harness and session ID a task's session was last started with                                                | launch      | `remit run`; `remit internal session-exec` for opencode                    | `remit run`, to resume            | until the task closes                                                                              |
| `returned/<repo>/<task>.json`         | the rejection already returned to the session                                                                    | watchd      | watchd's rejection return                                                  | watchd's rejection return         | until the task closes. Today it is kept forever                                                    |
| `return-notes/<repo>/<task>.json`     | review comments held for a restart, because the session was gone                                                 | watchd      | watchd's rejection return                                                  | `remit run`, which delivers them  | until delivered, or until the task closes                                                          |
| `validations/<repo>/<task>.json`      | a validate session on one review: its workspace, the review it covers, its verdict                               | validation  | watchd (start, respawn); `remit task verdict`                              | watchd, status, `remit approve`   | until the task closes or leaves review. Kept after a verdict, so that review isn't validated twice |
| `queue/<time>-<repo>-<bookmark>.json` | a message for a session, delivered once it's idle                                                                | messaging   | `remit run`, `remit session tell`, watchd (returns, PR relays, validation) | watchd                            | until delivered, or until its workspace is removed                                                 |
| `locks/<name>.lock`                   | flock locks: `watchd` (one instance; "is it running"), `land-<repo>-<bookmark>`, `ws-<repo>-<bookmark>`, `queue` | each holder | the holding process                                                        | whoever takes the lock            | held while the process runs. The empty files are harmless                                          |
| `remit.log`                           | the debug log: every run, notifications, messages, watchd's errors                                               | logging     | every command, watchd                                                      | `remit log`                       | trimmed past 1 MB                                                                                  |
| `version`                             | the state layout's version                                                                                       | core        | the migration that last ran                                                | every command, at start           | permanent; see [versioning.md](versioning.md#state)                                                |

The cache, in `$XDG_CACHE_HOME/remit/`:

| Record                        | Holds                                             | Owner         | Lifetime                                    |
| ----------------------------- | ------------------------------------------------- | ------------- | ------------------------------------------- |
| `github/accounts/<hash>.json` | the GitHub account a remote's SSH key answers for | forge adapter | until deleted; looked up again when missing |

## Marks in other tools

Remit also leaves state in the tools it drives. Each item is listed with
the component that owns it.

| Tool         | Item                                                                                                     | Owner              | Written by                                 | Read by                            | Lifetime                                                               |
| ------------ | -------------------------------------------------------------------------------------------------------- | ------------------ | ------------------------------------------ | ---------------------------------- | ---------------------------------------------------------------------- |
| task backend | `bookmark:NAME` label                                                                                    | launch             | `remit run`, or the user by hand           | everything that maps tasks to work | the task's life                                                        |
| task backend | `needs-info` label and its comment naming the missing field                                              | pickup             | watchd, with pickup on                     | pickup; the user                   | until the field is filled in                                           |
| task backend | `validating` label                                                                                       | validation         | watchd                                     | status, `remit approve`            | until the verdict, or the session is replaced                          |
| task backend | blocked status and reason (agent gone, rebase conflict, gaps to steer)                                   | watchd, validation | watchd; `remit task verdict gap`           | the user; `remit run`              | until `remit run` restarts the task or steering ends                   |
| task backend | comments: `Validated: …`, gap reports, accepted gaps                                                     | validation         | `remit task verdict`; validate sessions    | the user; revalidation             | the task's life                                                        |
| jj           | workspace `<dir>-<bookmark>`, and `-validate` or `-validate-epic` for validate sessions, beside the repo | launch, validation | `remit run`, watchd                        | everything                         | exactly as long as its bookmark (CONTEXT.md)                           |
| jj           | the bookmark                                                                                             | launch             | `remit run`; sessions move it with commits | landing                            | until it lands, is dropped (an approved plan) or is pruned             |
| multiplexer  | the session's tab, labelled `remit · <repo>/<bookmark>`                                                  | launch             | `remit run`, watchd                        | status, messaging, `remit session` | until its workspace is removed, or the user closes it (never reopened) |
| forge        | the pushed branch and its PR                                                                             | landing            | landing                                    | watchd's PR follow                 | until merged or closed; a landed branch is deleted from the remote     |
| forge        | PR comments ending in `<!-- remit -->`                                                                   | landing            | `remit task reply`                         | watchd, to skip relaying them      | the PR's life. watchd also accepts `<!-- ai-ws -->` for one release    |
| harness      | the session itself                                                                                       | harness            | the harness                                | `remit run`, through `sessions/`   | the harness's own                                                      |

The tab label is the only link between a bookmark and its tab, so it must
stay unique. That is why it carries the repo's short name.

A task with no `bookmark:` label has none of the items above. In progress or
blocked, it is unmanaged (CONTEXT.md): someone claimed it through td directly.
Only `remit run` adopts one (ADR-0008); until then Remit records nothing for
it.

## From today

- Records move from `~/.local/state/ai-ws/` to `~/.local/state/remit/`, and
  from basename keys to short-name keys.
- `repos/` leaves state. Registered repos are config (`repos.NAME` in
  `local.toml`). watchd no longer forgets a repo whose path is gone. It skips
  the repo and `remit doctor` reports it, with `remit repo remove NAME` as the
  fix.
- `accounts/` moves to the cache.
- `landed/`, `returned/`, `sessions/` and `validations/` get the lifetimes
  above. Today they are never deleted, so a reused bookmark name could find
  an old `landed` record and skip its landing.
- `finishing/` was left by the cut session summary. The migration deletes it.
- The tab label changes from `ai · <dir>-<bookmark>` and the PR marker from
  `<!-- ai-ws -->`. Both old forms are still recognised for one release.
- launchd's `watchd.log` goes. watchd writes its errors to `remit.log`, and
  the service's own output goes to the system's log.

The move is the first state migration ([versioning.md](versioning.md#state)).
