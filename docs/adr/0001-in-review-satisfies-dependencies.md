---
status: accepted
---

# An in-review dependency lets dependent work start

A task may start once every task it depends on is in review. It does not have
to wait for them to be approved. The agent builds the dependent task's bookmark
on top of the unreviewed one, and Kybern lands the stack in order. If only
approval counted, the chain would stall at every review and could never get
more than one task ahead of the user. That would defeat the point of letting
agents work down the dependency tree on their own.

## Consequences

Rejecting a task low in a stack means rebasing every bookmark above it, and
that work may need redoing. The user limits this by how much they let run at
once.

## Revisit when

Revisit if rejected stacks regularly cost more rework than the reviews they
avoided waiting on. To reverse the decision, change the dependency check so
only `closed` counts as satisfied. The stacking code can stay: it never
triggers when a dependency is already on trunk.

## Addendum: plan tasks count only once approved

A dependency on a plan task (CONTEXT.md Plan) is satisfied only when the plan
task is closed. In review is not enough. A plan has no bookmark to stack on,
and its build tasks carry out what it says. If they started while the plan was
in review, a rejected plan would waste all of their work, and the plan is the
part the user most wants to approve first.
