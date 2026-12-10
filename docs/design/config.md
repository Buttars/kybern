# Config design

Status: accepted 2026-12-09.

One config model replaces the five places settings live today: jj config
keys, `config.json`, environment variables, Nix options and labels. There are
three layers, and a narrower layer overrides a wider one:

1. **Global:** built-in defaults, then the user's files.
2. **Repo:** a registered repo's table in the same files.
3. **Task:** labels on the task.

A setting exists at the layers where it means something. Each key below says
which layers it has.

## Files

Both files live in `$XDG_CONFIG_HOME/remit/` (by default `~/.config/remit/`)
and are TOML.

- **`config.toml`** is the user's. They write it by hand, or Nix renders it.
  Remit only reads it.
- **`local.toml`** is written by Remit's commands: `config set` and `unset`,
  `pickup`, `repo add` and `remove`, and registration on `run`. It has the
  same schema, and its values override `config.toml`'s at the same layer.

Two files are needed because a Nix-rendered `config.toml` is a read-only
symlink into the store. `remit pickup on` has to work regardless. A user who
wants everything declarative leaves `local.toml` empty and declares repos and
pickup in Nix. `remit config show` and `remit doctor` report a key that
`local.toml` overrides, so the override is visible.

Precedence, lowest first:

```
defaults → config.toml → local.toml → config.toml [repos.NAME] → local.toml [repos.NAME] → labels
```

`REMIT_CONFIG_DIR` points Remit at another directory, for tests and trying
out a config. No other environment variable changes a setting.

## Schema

```toml
# Which adapter serves each seam. Only harness can be chosen until the
# adapter runner exists; the other seams have one adapter each.
[adapters]
tasks = "td"
multiplexer = "herdr"
forge = "github"
harness = "claude"                 # or "opencode"
environment = ["direnv", "devenv"]  # every one listed runs

# Settings of one adapter, read only by that adapter.
[adapter.claude.agents]
plan = { args = ["--permission-mode", "plan"] }
build = { args = ["--permission-mode", "default"] }
validate = { args = ["--permission-mode", "default"] }

[adapter.opencode.agents]
plan = { agent = "plan" }
build = { agent = "build" }
validate = { agent = "build" }

[adapter.herdr]
workspace = "agents"   # open session tabs in this herdr workspace

[adapter.github]
# login = "someone"    # usually set per repo; resolved when unset

[watchd]
check-interval = "30s"   # tasks and sessions
poll-interval = "120s"   # the forge, and the automatic prune

# Defaults for every repo, overridable per repo.
land = "pr"
pickup = false
max-sessions = 2
remove-after-landing = true
auto-prune = true

[repos.kybern]
path = "/home/me/Projects/kybern"
pickup = true

[repos.nix-config]
path = "/home/me/Projects/nix-config"
land = "push"
adapter.github.login = "someone-else"
```

### Keys

| Key                              | Layers       | Default                | Meaning                                                                                                       |
| -------------------------------- | ------------ | ---------------------- | ------------------------------------------------------------------------------------------------------------- |
| `adapters.SEAM`                  | global, repo | see above              | the adapter that serves a seam. Nothing is selected implicitly once the runner exists (ARCHITECTURE.md)       |
| `adapter.NAME.*`                 | global, repo | per adapter            | that adapter's own settings. The adapter declares and validates them                                          |
| `adapter.HARNESS.agents`         | global       | none                   | how the harness starts a session in each agent. An agent is configured when the active harness has an entry   |
| `adapter.herdr.workspace`        | global, repo | the caller's workspace | the herdr workspace new tabs open in, created when missing                                                    |
| `adapter.github.login`           | global, repo | resolved               | the GitHub account a repo is handled as. Resolved from a noreply `user.email`, then the push key's account    |
| `adapter.github.trusted-authors` | global, repo | `[]`                   | accounts without write access whose PR comments are still relayed, such as review bots ([trust.md](trust.md)) |
| `watchd.check-interval`          | global       | `30s`                  | how often watchd checks tasks and sessions                                                                    |
| `watchd.poll-interval`           | global       | `120s`                 | how often watchd polls the forge and prunes                                                                   |
| `land`                           | global, repo | `pr`                   | `pr` opens a PR; `push` pushes to trunk                                                                       |
| `pickup`                         | global, repo | `false`                | watchd starts sessions on specified tasks. It applies only in registered repos                                |
| `max-sessions`                   | global, repo | `2`                    | most sessions watchd keeps working on a repo's tasks, validate sessions included                              |
| `remove-after-landing`           | global, repo | `true`                 | remove a bookmark's workspace and tab once it lands                                                           |
| `auto-prune`                     | global, repo | `true`                 | watchd runs `remit prune` on its own                                                                          |
| `repos.NAME.path`                | repo         | required               | the repo's absolute path. NAME is its short name: the `repo:` label and the state key                         |

`max-agents` becomes `max-sessions`, because an agent is plan, build or
validate (CONTEXT.md) and the limit counts sessions.

### Task layer

Labels are the task layer. They are set in the task backend, not in a file.

| Label        | Overrides or adds                                                                           |
| ------------ | ------------------------------------------------------------------------------------------- |
| `agent:NAME` | the agent, otherwise plan for an epic and build for anything else                           |
| `hold`       | keeps the task out of pickup                                                                |
| `validate`   | validates the task when it enters review                                                    |
| `repo:NAME`  | the registered repo the task's bookmark lives in, otherwise the repo the task backend is in |

The labels Remit sets (`bookmark:`, `needs-info`, `validating`) are state, and
[state.md](state.md) lists them.

## Context, not config

Some environment variables describe the call rather than configure Remit.
They stay, and the adapter that owns each one reads it:

| Variable                                              | Set by             | Read for                                                      |
| ----------------------------------------------------- | ------------------ | ------------------------------------------------------------- |
| `REMIT_TASK`                                          | Remit, per session | the task `remit task …` acts on                               |
| `TD_TASK`                                             | Remit, per session | the td fork's own restriction, until `remit task` replaces it |
| `TD_MONITOR`                                          | td monitor         | waiting for Enter after a failure                             |
| `HERDR_ACTIVE_WORKSPACE_ID`                           | herdr              | the default workspace for new tabs                            |
| `XDG_CONFIG_HOME`, `XDG_STATE_HOME`, `XDG_CACHE_HOME` | the system         | where files live                                              |

These go away: `HERDR_AGENT` (now `adapters.harness`), `AI_WS_CHECK_INTERVAL`
and `AI_WS_WATCH_INTERVAL` (now `watchd.*`).

## td hooks

td finds Remit through its own environment variables. They are td's config,
not Remit's. The Nix module sets them, and the README shows them for other
installs:

```sh
TD_SEND_COMMAND="remit run --no-focus"
TD_REVIEW_COMMAND="remit diff"
TD_GO_COMMAND="remit session go"
TD_CLOSE_HOOK="remit internal hook closed"
```

The td adapter owns them once it exists, and `remit doctor` reports any that
are missing or point at something other than Remit.

## Validation

Every command loads the config first. When it doesn't parse, the command
fails with `run: remit doctor`, except `doctor` and `config`, which still run.
`remit doctor` is the checker, and reports:

- a file that doesn't parse, with the line;
- an unknown key, with the closest known one;
- a value of the wrong type or out of range, such as a non-positive interval
  or `max-sessions`;
- an adapter that isn't known, or a seam with none selected;
- a registered repo whose path is missing, or two repos with the same path;
- a `repo:` label naming an unregistered repo, or an `agent:` label naming an
  unconfigured agent;
- a `local.toml` value that overrides `config.toml`, as information;
- leftovers of the old model, each with its replacement: `ai-ws.*` jj keys,
  `~/.config/ai-ws/config.json`, `HERDR_AGENT`, `AI_WS_*`, and td hooks still
  pointing at `ai-ws` or `td-review`.

## Nix

This repo's flake exports a home-manager module:

```nix
programs.remit = {
  enable = true;
  settings = { adapters.harness = "opencode"; repos.kybern.path = "…"; };
  watchd.enable = true;   # systemd user service or launchd agent
  tdHooks.enable = true;  # sets the td hooks above
};
```

`settings` renders `config.toml`. Nothing else in Nix configures Remit, so
nix-config's `ai.ws.agents` and its `HERDR_AGENT` plumbing for watchd go.
The service needs no environment beyond a `PATH` that reaches the adapters'
tools.

## From today

| Today                                            | Becomes                                         |
| ------------------------------------------------ | ----------------------------------------------- |
| `ai-ws.land` (jj)                                | `land`                                          |
| `ai-ws.pickup` (jj)                              | `pickup`, set by `remit pickup`                 |
| `ai-ws.max-agents` (jj)                          | `max-sessions`                                  |
| `ai-ws.herdr-workspace` (jj)                     | `adapter.herdr.workspace`                       |
| `ai-ws.github-login` (jj)                        | `adapter.github.login`                          |
| `config.json` `agents.AGENT.HARNESS`             | `adapter.HARNESS.agents.AGENT`                  |
| `$HERDR_AGENT`                                   | `adapters.harness`                              |
| `$AI_WS_CHECK_INTERVAL`, `$AI_WS_WATCH_INTERVAL` | `watchd.check-interval`, `watchd.poll-interval` |
| nix-config `ai.ws.agents`, service env           | `programs.remit.settings`                       |
| registered repos in state (`repos/`)             | `repos.NAME` in `local.toml`                    |
| `repo:<dir>` resolved under `~/Projects`         | `repo:NAME` resolved through `repos.NAME.path`  |
| none                                             | `remove-after-landing`, `auto-prune`            |

`remit config migrate` carries existing settings over
([versioning.md](versioning.md#config)). Until it has, doctor reports each one.
