---
status: accepted
---

# Every external tool is an adapter, with no built-ins

The task backend, multiplexer, forge, agent harness and environment trust are
each reached through an adapter. Every adapter, including the ones we ship for
td, herdr and GitHub, is a separate plugin that speaks the same protocol. None
is compiled into the core. One pattern with no special cases is worth the
extra process hop. Today every call already shells out to a CLI, so the hop
costs little.

Adapters declare the capabilities they support, and each core feature names
the capabilities it needs. When a capability is missing, the feature either
degrades in a defined way or refuses and names the gap. Interfaces are designed
around the most capable tool, never the least, so supporting a weaker tool
never removes a feature.

jj is not behind an adapter. Workspaces, operation rollback, revsets and stack
rebasing run through the core, and a git adapter would have to emulate them or
drop stacking. jj is a stated requirement.
