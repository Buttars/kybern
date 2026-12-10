# CLI design

Status: accepted 2026-12-09.

Remit has one binary, `remit`. It replaces `ai-ws` and `td-review`. This
document is the target. It covers the features [FEATURES.md](../../FEATURES.md)
keeps, and the [mapping](#from-today) at the end lists today's commands. Settings
are covered in [config.md](config.md) and stored records in [state.md](state.md).

## Grammar

- **Journey verbs at the top level.** The commands a user runs every day are
  verbs that act on work: `remit run`, `remit diff`, `remit approve`.
- **Noun groups for everything else.** `remit task …` holds the commands
  sessions run, `remit session …` reaches a running session, and `remit repo …`,
  `remit config …`, `remit adapter …` and `remit internal …` hold the
  subsystems.
- **WORK is a task ID or a bookmark name.** A command that acts on work takes
  either one. An ID resolves to its task's `bookmark:` label. A name with
  several tasks acts on the bookmark: approval covers every in-review task on
  it, and a restart starts the bookmark's open task. A value that matches both
  is read as a task ID.
- **Flags go anywhere.** They may come before or after positional arguments,
  because td's hooks append the ID after any flags the hook command carries.
- **Free text goes in `-m`.** A message, reason or report is given with
  `-m TEXT`, or `-m -` to read it from stdin, never as a trailing positional.
- **No implicit commands.** An unknown command is a usage error. Nothing is
  done without a command; work always starts from a task.

## Commands

### Run work

`remit run WORK [--on BOOKMARK] [--no-focus] [--force]`
: Start a session on a task, or restart one. It creates the workspace and
bookmark when the task has none, opens the session's tab and sends the opening
prompt, which names the plan tasks to read. A task with a recorded session
resumes it when the harness can, and gets any review comments it missed. It is
refused, naming the reason, for a task that isn't open or isn't specified.
Unless `--force` is given, it is also refused for a held or deferred task, a
task whose dependency isn't ready, and an epic none of whose open children
could start (each child is listed with what stops it). `--on` builds on
BOOKMARK instead of `trunk()` or the dependency's bookmark. `--no-focus`
leaves focus where it is. A blocked task is unblocked when it starts.

`remit pickup on|off`
: Let watchd start sessions on this repo's tasks, or stop it. Turning it on
registers the repo when it isn't registered.

### Review

`remit diff [WORK]`
: Open the bookmark's own commits (from the nearest bookmark below) in the
diff viewer. Without WORK, pick among the bookmarks of in-review tasks.

`remit approve [WORK…] [--all] [-m TEXT]`
: Approve the in-review tasks on each bookmark. Inside a workspace, WORK
defaults to its bookmark. Outside one, it picks among every in-review
bookmark, or takes them all with `--all`. Approving a validating task warns
first, then approves it. Approving the last open task on a bookmark queues it
for watchd to land. Approving a plan drops its bookmark instead.

### Land and recover

`remit land WORK`
: Recovery only: retry a landing that was refused. A refused landing names
this command. Approval is the normal path, and watchd lands what it queues.
It moves the bookmark over commits its session made past it, rebases onto
`trunk()`, then opens a PR or pushes to trunk. It waits while a bookmark
below it hasn't landed.

`remit done WORK`
: Remove one workspace, its bookmark's tab and its records. Refused while the
workspace has uncommitted changes.

`remit prune`
: Remove every workspace whose bookmark landed, was deleted, or whose PR
merged, and start following any open PR it finds for a bookmark. watchd runs
the same sweep on its own unless the repo turns it off (`auto-prune`).

### Operate

`remit status [WORK] [--json]`
: One row per workspace: bookmark, tasks, agent, session state, PR and CI. A
column it can't read shows `?`. With WORK it prints one row. It reports state
only. Anything wrong is a doctor finding.

`remit doctor [--json]`
: Every finding in this repo and in Remit's setup, each with its subject,
what is wrong and its fix. The fix is a command when the fix is mechanical,
otherwise the decision to make. It opens with the context it resolved:
repo name, active adapters, and the forge account this repo is handled as
(today's `whoami`). It covers tasks, config (see
[config.md](config.md#validation)), state, the flags `status` used to show,
and missing adapter capabilities. It changes nothing, and exits 1 when it has
findings.

`remit log [-f]`
: Print the debug log, or follow it with `-f`. It covers every run and its
outcome, notifications, queued and delivered messages, and watchd's own
errors.

`remit watchd`
: Run the background service. Landing needs it, so commands that queue work
for it warn when it isn't running.

### Reach a session (`remit session`)

`remit session go [WORK]`
: Focus the session's tab. Without WORK, pick among open tasks that have a
bookmark.

`remit session tell WORK -m TEXT`
: Queue a message for the session. It's delivered once the session is idle.

`remit session screen WORK`
: Print what the session's tab shows now.

These are the commands skills and scripts use to reach a session. Nothing
outside the multiplexer adapter calls the multiplexer directly.

### Registered repos (`remit repo`)

`remit repo list [--json]`, `remit repo add [PATH] [--name NAME]`,
`remit repo remove NAME`
: Manage registered repos. `add` defaults to the current repo, and to its
directory name made unique. `run` and `pickup on` add the repo when it isn't
registered and print the name they chose. Removing a repo stops watchd from
acting in it and keeps its workspaces.

### Config (`remit config`)

`remit config show [--repo NAME] [--json]`
: The effective settings, each with the layer it came from.

`remit config get KEY [--repo NAME]`, `remit config set KEY VALUE [--repo NAME]`,
`remit config unset KEY [--repo NAME]`
: Read or change one setting. See [config.md](config.md#files) for where
changes are written.

`remit config migrate`
: Write the settings of the old model (`ai-ws.*` jj keys, `config.json`,
environment variables) into `local.toml`, and print what can be deleted
([versioning.md](versioning.md#config)).

### Adapters (`remit adapter`)

`list`, `use SEAM NAME`, `new`, `check NAME`, as ARCHITECTURE.md describes.
They aren't built yet. The group name is reserved for them.

### Agent-facing commands (`remit task`)

Every command a session runs is in this group, and nothing else in it is for
the user. With `REMIT_TASK` set, which Remit sets in every session, the task
is implied. `start`, `log`, `handoff`, `review`, `block`, `verdict` and
`reply` act only on that task. `create`, `comment` and `show` may name any
task. No command in the group approves or closes a task.

| Command                                                                                             | Does                                                                                   |
| --------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------- |
| `remit task start`                                                                                  | mark the task in progress                                                              |
| `remit task log -m TEXT [--decision\|--blocker]`                                                    | record a decision or blocker                                                           |
| `remit task handoff [--done\|--remaining\|--decision\|--uncertain\|--verified\|--unverified TEXT]…` | record the handoff, td's fields. Refused without a verification record                 |
| `remit task review`                                                                                 | submit for review. Refused when the latest handoff records no verification             |
| `remit task block -m QUESTION` / `remit task unblock`                                               | block on a question for the user; unblock once answered                                |
| `remit task show ID`                                                                                | a task's description, criteria and comments, such as a plan                            |
| `remit task create TITLE -d GOAL [--acceptance TEXT] [--depends-on ID…] [--epic ID] [--label L…]`   | create a task (plan sessions, steering)                                                |
| `remit task comment ID -m TEXT`                                                                     | comment on a task, such as the one `Plan:` comment                                     |
| `remit task verdict pass\|fail -m TEXT`                                                             | a validate session's verdict on a task. `fail` rejects it back to its build session    |
| `remit task verdict pass\|gap -m TEXT`, `remit task verdict steered`                                | an epic's verdicts: pass; or report gaps and block for steering, then end the steering |
| `remit task reply -m TEXT [--pr N]`                                                                 | comment on the bookmark's PR with the agent marker, so watchd doesn't relay it back    |

The agent contract documents these commands. Until the task-backend adapter
exists, sessions keep using td's own commands, which the fork restricts.

### Plumbing (`remit internal`)

This group is hidden from the main help. It holds entry points for other
programs: `remit internal hook closed ID` (td's close hook),
`remit internal session-exec …` (opencode session creation), and later ones
the adapters need. Their arguments aren't a stable interface.

## Labels

Labels are the task layer of config ([config.md](config.md#task-layer)). The
names stay short because td monitor shows them:

- Set by the user: `agent:NAME`, `hold`, `validate`, `repo:NAME`.
- Set by Remit: `bookmark:NAME`, `needs-info`, `validating`. The user may set
  `bookmark:NAME` by hand to put a task on an existing bookmark.

## Output and errors

- **Streams.** Results go to stdout. Progress, warnings and errors go to
  stderr, prefixed `remit:`.
- **JSON.** Every command that prints data takes `--json` (`status`,
  `doctor`, `repo list`, `config show`, `task show`). JSON output is a stable
  interface; the human format isn't.
- **Refusals name their way forward.** A refusal says what was refused, why,
  and what to run next:

  ```
  remit: td-1a2b3c not started: dependency td-9f8e7d is open
    run: remit run td-9f8e7d, or remit run td-1a2b3c --force
  ```

  When no command can fix it, the `run:` line becomes `decide:` and names the
  decision. The same holds for notifications and for reasons a task is
  blocked: `agent gone: tab closed. run: remit run td-1a2b3c`.

- **Exit codes.** 0 for success, 1 for an error, a refusal or doctor
  findings, 2 for a usage error. A landing that is queued behind a parent
  exits 0 and says it's waiting.
- **Called from the task backend's UI.** When the backend's UI ran the
  command (td monitor sets `TD_MONITOR`), a failure waits for Enter so the
  message isn't redrawn over.
- **Every run is logged** with its arguments, directory, `REMIT_TASK` and
  outcome.

## Help

`remit help`, `remit --help` and `remit help COMMAND` print help.
`remit --version` prints the version ([versioning.md](versioning.md)). The main
help lists the commands by journey stage and points to `remit help config`
and `remit help labels`. The `internal` group isn't listed.

## From today

| Today                                           | Becomes                                     |
| ----------------------------------------------- | ------------------------------------------- |
| `ai-ws task ID [flags]`                         | `remit run WORK [flags]`                    |
| `ai-ws land NAME`                               | `remit land WORK`                           |
| `ai-ws done NAME`                               | `remit done WORK`                           |
| `ai-ws validate pass\|fail ID VERDICT`          | `remit task verdict pass\|fail -m TEXT`     |
| `ai-ws validate gap EPIC REPORT`                | `remit task verdict gap -m TEXT`            |
| `ai-ws validate steered EPIC`                   | `remit task verdict steered`                |
| `ai-ws tell NAME MESSAGE`                       | `remit session tell WORK -m TEXT`           |
| `ai-ws reply PR MESSAGE`                        | `remit task reply -m TEXT [--pr N]`         |
| `ai-ws pickup on\|off`                          | `remit pickup on\|off`                      |
| `ai-ws prune`                                   | `remit prune`                               |
| `ai-ws status`                                  | `remit status [WORK] [--json]` (state only) |
| `ai-ws doctor [--json]`                         | `remit doctor [--json]`                     |
| `ai-ws whoami`                                  | the context header of `remit doctor`        |
| `ai-ws log [-f]`                                | `remit log [-f]`                            |
| `ai-ws watchd`                                  | `remit watchd`                              |
| `ai-ws session-exec`                            | `remit internal session-exec`               |
| `ai-ws agent-exec`                              | removed (agent GitHub account is cut)       |
| `ai-ws NAME` (workspace without a task)         | removed: a usage error                      |
| `td-review ID`, `td-review`                     | `remit diff [WORK]`                         |
| `td-review approve [--all] [td flags]`          | `remit approve [WORK…] [--all] [-m TEXT]`   |
| `td-review go [ID]`                             | `remit session go [WORK]`                   |
| `td-review --closed ID`                         | `remit internal hook closed ID`             |
| td `start/log/handoff/review/block` in sessions | `remit task …`                              |

`ai-ws` stays as an alias for one release (ADR-0006), and prints the `remit`
command to use instead.

## Coverage

Every feature FEATURES.md keeps, merges or redesigns, and where it's reached.
"watchd" means it happens on its own. The config keys are defined in
[config.md](config.md).

| Stage        | Feature                                                     | Reached through                                                   |
| ------------ | ----------------------------------------------------------- | ----------------------------------------------------------------- |
| Write intent | Specified tasks; epics with outcomes                        | the task backend; `remit task create`; `remit doctor`             |
|              | `agent:NAME`, default agent                                 | label; `adapter.<harness>.agents`                                 |
|              | Plan tasks and their `Plan:` comment                        | `remit task comment`, `remit task show`; `remit approve` drops it |
|              | `hold`, defer                                               | label; the task backend's defer                                   |
|              | `needs-info`                                                | watchd, with pickup on; `remit doctor` always                     |
|              | `validate` label                                            | label                                                             |
|              | `repo:` label                                               | label naming a registered repo; `remit repo`                      |
| Run work     | Start with `--on`, `--no-focus`, `--force`; refusals        | `remit run`                                                       |
|              | Bookmark naming; opening prompt                             | `remit run`                                                       |
|              | Session started in its agent; harness choice                | `adapters.harness`; `adapter.<harness>.agents`                    |
|              | Tabs in a named multiplexer workspace                       | `adapter.herdr.workspace`                                         |
|              | Resume a session on restart                                 | `remit run`                                                       |
|              | Unattended pickup, priority, slots                          | `remit pickup`; `pickup`, `max-sessions`; watchd                  |
|              | Stacking on dependencies in review                          | `remit run`; watchd                                               |
|              | direnv and devenv allowed                                   | `adapters.environment`                                            |
|              | Message queue and tell                                      | `remit session tell`; watchd delivers                             |
|              | Agent-gone blocking; conflict blocking                      | watchd; the block reason names `remit run`                        |
|              | Reaching a session                                          | `remit session go\|tell\|screen`; `remit status WORK`             |
| Review       | Diff of a bookmark's own commits; picker                    | `remit diff`                                                      |
|              | Approve, `--all`, validating warning                        | `remit approve`                                                   |
|              | Task and epic validation; respawn                           | watchd; `remit task verdict`                                      |
|              | Verdicts                                                    | `remit task verdict pass\|fail\|gap\|steered`                     |
|              | `validating` marker                                         | label set by watchd                                               |
| Steer        | Rejections returned; gap report; fix tasks and revalidation | watchd; `remit task verdict`; `remit task create`                 |
| Land         | Approval queues; watchd lands                               | `remit approve`; watchd                                           |
|              | Recovery landing                                            | `remit land`                                                      |
|              | PR mode and push mode                                       | `land`                                                            |
|              | Advance, freshen, conflict revert, waiting bookmarks        | watchd; `remit land`                                              |
|              | PR comments, checks and conflicts relayed; marker and reply | watchd; `remit task reply`                                        |
|              | Merge handling; PR closed; following a PR                   | watchd; `remit prune`                                             |
|              | Approved plan drops its bookmark                            | `remit approve`                                                   |
|              | Handoff covers decisions and what's left                    | `remit task handoff`; the agent contract                          |
| Recover      | Restart a blocked task                                      | `remit run`; td monitor's `W` (`TD_SEND_COMMAND`)                 |
|              | Finish one workspace; sweep                                 | `remit done`; `remit prune`                                       |
|              | Automatic removal after landing; automatic prune            | `remove-after-landing`, `auto-prune`                              |
|              | Doctor                                                      | `remit doctor`                                                    |
| Operate      | Status; pickup; watchd; log; notifications                  | `remit status`, `pickup`, `watchd`, `log`; watchd notifies        |
|              | td monitor keybinds and the Enter pause                     | td hooks ([config.md](config.md#td-hooks)); `TD_MONITOR`          |
|              | Per-repo login resolution                                   | `adapter.github.login`; the `remit doctor` header                 |
|              | One binary; plumbing out of the main help                   | `remit`; `remit internal`                                         |
|              | One config model; state by registered repo                  | [config.md](config.md); [state.md](state.md)                      |
