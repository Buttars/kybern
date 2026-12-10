---
status: accepted
---

# Adapters are one-shot programs

Remit runs an adapter once per operation: one JSON request on stdin, one JSON
response on stdout, then the process exits
([adapter-protocol.md](../adapter-protocol.md)). Adapters are not long-lived
servers that Remit talks to over a socket or a pipe, and they are not
compiled into Remit. The one exception is `watch`, a single request whose
response is a stream of events, for tools that can push them.

We rejected **long-lived adapters** (a JSON-RPC process per adapter, started
once and kept running, the way language servers work). They save a process
start per call, but Remit then has to supervise every adapter: start it, notice
it died, restart it, and recover requests that were in flight. watchd is
already the one process that must survive being stopped at any moment
(reliability.md), and every long-lived adapter would be another. They also
put state in memory that a crash loses, and make an adapter harder to write: a
bash script can answer one request, but not run a request loop. The calls
they would speed up already shell out to a CLI (td, herdr, gh) that starts a
process of its own, and watchd polls every 30 s, so a second process start per
call costs little.

We rejected **compiled-in adapters** (Go interfaces built into the binary, or
Go plugins) for the reasons in ADR-0004: shipped adapters would be special
cases, and a new tool would need a Go build of Remit. Go plugins also require
the exact toolchain and dependency versions Remit was built with, which rules
out installing one beside a released binary.

## Consequences

- An adapter in any language, bash included, is a file in the adapter
  directory. Nothing has to be running for it to work.
- Every operation pays a process start, and an adapter that needs several of
  its tool's calls to answer one operation pays them each time. Operations
  are shaped to need few calls: a `show` returns a task with its comments,
  logs and handoff in one response.
- Adapters keep no state between calls except in their own tool. Remit owns
  every record (state.md), so idempotence lives in Remit's handlers, not in
  adapters.
- Remit caches the handshake per process, and watchd re-reads it when the
  adapter's file changes, so the handshake doesn't double every call.
- Tools that push events need one long-running process each, through `watch`.
  If it dies, watchd falls back to polling, so it never needs supervising for
  correctness.

## Revisit when

Revisit if process starts show up in watchd's loop time at the target load
(three to eight sessions across several repos), or a tool worth supporting can
only be reached through a session that is expensive to open per call.
