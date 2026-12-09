---
status: accepted
---

# Run our own td fork while upstreaming its changes

Kybern depends on td features that upstream does not have: close hooks,
task-scoped commands and verified handoffs. We host and build a td fork that
carries them, and propose each change upstream separately. We can't block on
upstream review, and keeping a fork is cheaper than writing our own task
store. td is also only the first task backend behind an adapter, so the fork
is a requirement of that adapter, not of the core.

## Revisit when

Drop the fork for each feature as upstream accepts it. Once none is left, the
adapter builds against upstream td.
