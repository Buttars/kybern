---
status: accepted
---

# Specified tasks start without a separate go-ahead

An agent may pick up any open td task that is specified: it has a goal and
acceptance criteria. No separate release marker is needed. This applies to
tasks the user writes by hand as well as to tasks agents create. We chose it to
try a more automated workflow. As a result, writing a full task is also
permission to start it.

## Consequences

To keep a task from starting, its author must leave it unspecified or hold it
explicitly. When this ships, every task already specified in the backlog
becomes eligible at once.

## Revisit when

Revisit if agents start work the user meant only to record. To go back to more
human control, add a release marker that the pickup check requires alongside
the specified check. Everything else can stay as it is.

## Addendum: plan tasks need only a description

A plan task (CONTEXT.md Plan) counts as specified with a description alone.
Its acceptance is the user approving its `Plan:` comment, so there are no
criteria to write before it runs. As a result, a description-only task
labelled `agent:plan` is also permission to start planning. Hold it to keep it
from starting. Epics are still never picked up. Its build tasks still need
acceptance criteria and cannot start until the plan is approved (ADR-0001).
