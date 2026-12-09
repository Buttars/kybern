---
status: accepted
---

# Validation is a stage, not a task

Work is validated as a status between In review and approval, not as a
separate validate task. Plan stays a task because it produces intent the user
approves and tasks that depend on it. A validate task would only carry a
verdict: it has nothing to land and nothing for the user to judge, and
keeping it in step with the build it checks needed reopening and auto-closing
rules. Every epic is validated against its outcomes once all its tasks are in
review. A task is validated only when labelled for it.

## Consequences

The task backend must represent Validating. Backends without custom statuses
need an adapter mapping, such as td's `in_review` plus a marker.
