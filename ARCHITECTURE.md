# Architecture

Terms in this document are defined in [CONTEXT.md](CONTEXT.md). Decisions are
recorded in [docs/adr](docs/adr).

## Purpose

Intent in, judgement out. The user writes tasks that say what they want and
decides whether the result is good enough: they approve it, steer gaps and
merge it. Kybern does everything in between. It starts sessions on specified
tasks, gives each one a workspace and bookmark, stacks dependent work, returns
rejections, validates the result and lands what is approved.

## Goals

- Many agents work at once, each in its own workspace, without the user
  coordinating them.
- The user spends their time only on intent and judgement. Anything mechanical
  between the two is automated or reduced to one command.
- Dependent work keeps moving while earlier work waits for review (ADR-0001).
- Every external tool can be swapped without changing the core (ADR-0004).
- When something stops (a session gone, a conflict, a missing field), the task
  says why and names the command that resumes it.

## Non-goals

- **Plain git.** jj is a requirement. Workspaces, operation rollback, revsets
  and stack rebasing are core behaviour, and emulating them on git would mean
  dropping stacking (ADR-0004).
- **Multiple machines.** One machine runs watchd and every session for its
  registered repos. State lives in local files, and nothing coordinates two
  machines working the same tasks.
- **Merging AI tasks with project tracking.** The task backend holds the steps
  agents take to carry out agreed work. Features and bugs that a team follows
  stay in the project's own tracker. A task may link to a ticket, but Kybern
  never creates, updates or replaces tickets.

## Success criteria

- A specified task moves from open to proposed or landed with no user action
  other than approving it.
- Every task that stops gets a reason and a resume command, either on the task
  or from `ai-ws doctor`.
- Swapping one tool for another of the same kind (for example, a different
  harness or multiplexer) only means writing an adapter. The core doesn't
  change.
- A missing capability never fails silently. The feature that needs it either
  degrades in its documented way or refuses and names the capability.

## Shape

```
          user: tasks, approvals, steering, merges
                            │
┌───────────────────────────┴────────────────────────────────┐
│ core                                                       │
│ pickup · launch · review · validation · landing · watchd   │
│ jj: workspaces, bookmarks, stacks, rebases                 │
└──┬──────────┬────────────┬───────────┬─────────────┬───────┘
   │          │            │           │             │
 tasks   multiplexer     forge      harness     environment
  td        herdr        GitHub   claude/opencode direnv/devenv
```

The core holds every rule in CONTEXT.md and the ADRs. Each seam below it
reaches exactly one kind of external tool.

## Seams

| Seam              | Answers                                                                             | Today                                      |
| ----------------- | ----------------------------------------------------------------------------------- | ------------------------------------------ |
| Task backend      | which tasks exist, their status, labels, dependencies and comments; changes to them | td fork (`internal/td`, ADR-0003)          |
| Multiplexer       | open, focus and close a session's tab; is it idle; send it a message                | herdr (`internal/herdr`)                   |
| Forge             | open a PR, read its reviews, checks and merge state, comment as the agent           | GitHub via `gh` (`internal/gh`)            |
| Agent harness     | start a session in a named agent with a prompt                                      | claude, opencode (`internal/ws/launch.go`) |
| Environment trust | let a new workspace's dev shell load without a prompt                               | direnv, devenv (`internal/ws`)             |

jj isn't a seam. The core calls it directly (`internal/jj`).

## Adapters

Every seam is reached through an adapter. Each adapter is a separate plugin
that speaks one shared protocol, including the ones Kybern ships for td,
herdr and GitHub (ADR-0004). None is compiled into the core. Today every
call already shells out to a CLI, so running each adapter as its own process
costs about the same.

Today the adapters are Go packages inside the core. Moving them out of the
core is the main structural work left (see Migration order).

## Capabilities

An adapter declares the capabilities it supports, and each core feature names
the capabilities it needs. When one is missing, the feature does one of two
things:

- **Degrades in a defined way.** For example, with no custom statuses,
  Validating is `in_review` plus a `validating` label (ADR-0005). With no PRs,
  a bookmark lands by pushing to trunk.
- **Refuses and names the gap.** The refusal says which feature can't run and
  which capability its adapter lacks. `ai-ws doctor` lists these.

Interfaces are designed around the most capable tool, never the least, so
supporting a weaker tool never removes a feature.

## Event dispatch

watchd is the one long-running process. Today it learns about changes in two
ways:

- **Hooks.** The task backend calls Kybern at the moment something happens:
  td's review hook opens the bookmark's diff, and its close hook queues a
  landing, so `td approve` returns at once.
- **Polling.** On each tick, watchd delivers queued messages to idle sessions
  and lands queued bookmarks. On each check interval (30 s), it handles
  pickup, rejections, gone sessions, conflicts and validation. On each poll
  interval (120 s), it reads PRs and prunes finished workspaces.

The target is for adapters to deliver events, such as a task's status
changing, a session going idle or a PR being reviewed or merged. watchd then
dispatches each event to the core feature that handles it. "Push events" is
one more capability: an adapter whose tool can push events delivers them,
and for any other adapter watchd keeps polling at the current intervals.
Handlers must be idempotent, because a polled adapter can report the same
change twice.

## Migration order

Phase A (extracting ai-ws from nix-config into this repo) is done. The rest
is ordered so each step ships on its own and the tool keeps working
throughout:

1. **Adapter protocol and capabilities.** Define the protocol and the
   capability list, and move one seam behind it in-process. The task backend
   comes first because it has the widest interface, so it tests the protocol
   hardest.
2. **Out-of-process adapters.** Run the td adapter as a plugin, then
   multiplexer, forge, harness and environment trust in that order. After this
   step, no adapter is compiled into the core.
3. **Capability checks.** Each feature names its capabilities. Missing ones
   degrade or refuse as described above, and `ai-ws doctor` reports them.
4. **Event dispatch.** Adapters that can push events deliver them, and
   polling remains for the ones that can't.
5. **Rename the CLI** from `ai-ws` to `kybern`, keeping `ai-ws` as an alias
   for one release.
