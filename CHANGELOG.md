# Changelog

Changes a user would notice, newest first. Remit has no releases yet; versions
will follow semver once the first one ships.

## Unreleased

### Changed

- watchd is the only landing path: approval queues the bookmark and watchd
  lands it. `ai-ws land` remains as the recovery command a refused landing
  names.
- A landed workspace is removed at once. The handoff replaces the session
  summary agents wrote before their workspace closed.
- Restarting a task resumes its harness session where the harness can, and a
  tab the user closed is never reopened.
- Landing deletes the bookmark's branch from the remote.

### Removed

- `ai-ws NAME`, the workspace without a task. Work starts from a task.
- The agent GitHub account (`agent-exec`, `agent_token_files`).

### Fixed

- Landing targets trunk's own bookmark, not a merged one beside it.
- watchd writes its own errors to the debug log.
- A state record that does not parse is skipped instead of stalling watchd
  for every repo, and `ai-ws doctor` reports its path.
