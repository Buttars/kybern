---
status: accepted
---

# Unmanaged tasks are adopted only on request

A task someone starts with td directly, outside a workspace, is unmanaged
(CONTEXT.md): in progress with no `bookmark:` label. `remit run` adopts it
when asked. It labels the task, adds the workspace and bookmark, leaves a
comment naming the td session that had started it, then unstarts the task so
the new session's `td start` succeeds, since td refuses a second session's
start while the first holds it. Pickup never adopts. `td-review go` doesn't
guess an agent for it, and `remit doctor` doesn't report it.

Adoption is refused while the main checkout has uncommitted changes. They are
likely the task's work, and a workspace started from trunk would leave them
behind, so the work would be done twice.

We rejected **refusing every task that isn't open**, the earlier rule. It
left a task started outside Remit with no way in short of `td unstart` by
hand, and td monitor's keys printed errors that named no fix.

We rejected **adopting through pickup**. Remit can't tell whether the session
that started the task is still running: a td session ID doesn't map to a
multiplexer pane. Pickup could put a second agent on work already under way.
A user pressing send knows which it is.

We rejected **focusing a guessed agent** for `td-review go`. The multiplexer
reports agents only by working directory, and the main checkout often has
several, so a guess would often land on the wrong one. The error says the task
is unmanaged and that `remit run` moves it into a workspace.

We rejected **a doctor finding**. Doctor's findings mean something needs
fixing, and an unmanaged task is usually deliberate, for example work only the
user can do. `remit status` lists unmanaged tasks in a row of their own.

## Consequences

- Unstarting happens last, after the `bookmark:` label is on, so pickup can't
  take the task while it is briefly open. The launch record keeps the session
  being replaced, and a resumed launch unstarts only while that session still
  holds the task, never the new one.
- Uncommitted work is caught, but work the earlier session committed in the
  main checkout and didn't land isn't: the new workspace still starts from
  trunk without it.
- The earlier session may still be running after adoption. The comment on the
  task says which session it was and where.
- Doctor no longer reports a task in review without a bookmark. It is
  unmanaged work that finished, and approval already handles it: the close
  hook finds nothing to land.

## Revisit when

Revisit if the multiplexer or the harness can map a td session to a live pane.
Adoption could then check that the earlier session has ended, and `go` could
focus it.
