# Trust model

Status: accepted 2026-12-09.

What Remit trusts agents and the tools around it with, and where that trust
stops. Remit is built for one user on one machine (ARCHITECTURE.md), so the
model guards against mistakes and against text from outside that boundary. It
is not a sandbox against a hostile session.

## The boundary

| Source                                                | Trusted                        | Why                                                      |
| ----------------------------------------------------- | ------------------------------ | -------------------------------------------------------- |
| The user                                              | yes                            | intent and judgement are theirs                          |
| Sessions                                              | within the limits below        | they act for the user, on one task each                  |
| The task backend (tasks, comments, rejection reasons) | yes                            | only the user and their sessions write to it             |
| Repo content on trunk                                 | yes                            | it was reviewed and landed                               |
| Repo content on a bookmark that hasn't landed         | not for anything that executes | an agent wrote it, and the user hasn't reviewed it       |
| Forge content from accounts with write access         | yes                            | collaborators, and the user's own review                 |
| Forge content from anyone else                        | no                             | on a public repo that is anyone, and it reaches a prompt |

## Rules

### Sessions act as the user

A session inherits the user's environment and credentials: gh, ssh, git and
any token in the environment. Remit doesn't scrub them, because a session must
push its bookmark and read its PR.

The harness's own permission mode is the boundary on what a session does to
the machine. Remit never adds a flag that skips or widens it. Each agent's
permission mode is the user's choice in `adapter.HARNESS.agents`
([config.md](config.md#keys)).

Everything Remit itself does on the forge, `remit task reply` included, uses
the account the repo is handled as (`adapter.github.login`).

### A session runs only its own task's commands

With `REMIT_TASK` set, which Remit sets in every session, the only commands
that run are:

- the `remit task` group, scoped to that task as [cli.md](cli.md#agent-facing-commands-remit-task)
  describes;
- read-only commands: `status`, `diff`, `doctor`, `log`, `help`,
  `config show` and `get`, `repo list`.

Everything else is refused with `remit: not available in a session
(REMIT_TASK=ID)`. That covers `run`, `approve`, `land`, `done`, `prune`,
`pickup`, `session`, `repo add` and `remove`, `config set` and `unset`, and
`watchd`. No session approves or closes work, and only a validate session
gives a verdict, on its own task.

This guards against an agent stepping outside its task by mistake. A session
that sets out to can unset `REMIT_TASK` or call jj and gh directly; the
harness's permission mode is what stops that.

### Landing needs approval

`remit land` refuses a bookmark unless every task on it is approved,
whoever runs it. Only watchd and the user land work, and only landing moves
trunk. A session pushes only its own bookmark.

A landing refusal that needs the session to fix something (uncommitted
changes, commits off the bookmark's line, a rebase conflict) tells the session
to fix it and hand off. Its `run:` line names `remit land WORK` for the user.

### The dev shell loads only from reviewed files

A new workspace's dev shell is allowed without a prompt only when the files
the environment adapter would allow match `trunk()`: `.envrc` for direnv;
`devenv.nix`, `devenv.yaml` and `devenv.lock` for devenv. When any differs,
which happens when a stacked or validate workspace sits on a bookmark that
changed them, Remit doesn't allow it. The opening prompt says the dev shell
isn't loaded and why. `remit doctor` reports it with `direnv allow PATH` or
`devenv allow` as the user's decision.

Files the shell reads in turn, such as a `.env` that `.envrc` sources, aren't
compared.

### Only collaborators reach a session through the forge

watchd relays a PR review or comment to the session only when its author has
write access to the repo, or is listed in `adapter.github.trusted-authors`
(for review bots). Anyone else's is notified to the user with the PR link, and
the user may pass it on with `remit session tell`.

The agent marker (`<!-- remit -->`) skips a comment only when the repo's own
account wrote it. Otherwise anyone could hide a comment from the relay by
adding the marker.

Failing check names are relayed whoever triggered the run. Sessions' PRs come
from the user's branches, so their workflows are the repo's own.

### Task backend text is trusted

Rejection reasons and comments are passed into prompts word for word. The task
backend's writers are the user and their sessions, so this needs no filter.
A session's comment on another task is the one route by which one session's
text reaches another session; it stays inside the boundary.

### No shell is built from task data

External tools run as argument lists, never through a shell. Where an adapter
must hand a multiplexer a command line, every part is quoted, the harness
name included. Bookmark names are slugged to `[a-z0-9-]`.

## From today

| Today                                                                | Becomes                                                    |
| -------------------------------------------------------------------- | ---------------------------------------------------------- |
| Sessions may run every `ai-ws` command                               | the session rule above (`TD_TASK` until `REMIT_TASK`)      |
| `ai-ws land` lands any bookmark; refusals tell the session to run it | approval required; the user runs it                        |
| `.envrc` and `devenv.nix` allowed in every new workspace, unread     | allowed only when they match `trunk()`                     |
| PR comments relayed from every author; the marker hides any comment  | write access or `trusted-authors`; marker from own account |
| `ai-ws reply` posts as gh's active account                           | the repo's resolved account                                |
| `$HERDR_AGENT` put into the tab's command line unquoted              | quoted; `adapters.harness`                                 |
