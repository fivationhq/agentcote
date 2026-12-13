# Agent Instructions

These rules apply to every coding agent working in this repository.

## Privacy and Fixtures

- **Never put personal data in this repository.** No real names, organizations, filesystem paths, email addresses, project names, or machine names in code, tests, docs, or commit messages.
- Use only the standard fictitious fixtures:
  - Workspaces: `Acme`, `Globex`, `Initech`, `Personal`
  - Projects: `demo-*`
  - Domains/emails: `example.com` (e.g. `owner@example.com`, `hub.example.com`)
- **Do not read from any personal knowledge or memory store** while working in this repository.
- Never print or commit the contents of `~/.config/agent-hub/private-terms.txt`.
- Never bypass git hooks (`--no-verify` is forbidden).

## Architecture and Safety Rules

- **All HTTP calls in the CLI must go through `cli/internal/hubclient`.** No other CLI package may import `net/http`.
- **Monitor-only hooks must never block.** `hub emit` must always exit `0`, must never emit block/continue/decision payloads to stdout, and must enforce a 2 s timeout on all network calls so hook invocations complete within 3 s even when the hub is unreachable.
- **Nodes have no direct collection write rules.** All node writes go through `/api/hub/*` routes that validate node identity, workspace scope, and revocation status.
- **Server time is authoritative.** Ignore client timestamps for event ordering and staleness.
