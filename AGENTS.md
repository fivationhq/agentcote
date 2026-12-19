# Instructions for agents working on this repository

These rules apply to every coding agent (Claude Code, Codex, Antigravity, others) that **changes this repository**. For agents that only **use** AgentCote in another project, read [docs/agents/using-agentcote.md](docs/agents/using-agentcote.md) instead.

## Privacy and fixtures

- **Never put personal data in this repository.** No real names, organizations, filesystem paths, email addresses, project names or machine names in code, tests, docs or commit messages.
- Use only these fictitious fixtures:
  - Workspaces: `Acme`, `Globex`, `Initech`, `Personal`
  - Projects: `demo-*`
  - Orgs, domains and emails: `example-org`, `example.com` (for example `owner@example.com`, `cote.example.com`)
- The one exception is the project's own home, `github.com/fivationhq/agentcote`, its tap `fivationhq/tap`, and the maintainer/sponsor Fivation AB (`fivation.com`).
- **Don't read from any personal knowledge or memory store** while working in this repository.
- Never print or commit the contents of `~/.config/agentcote/private-terms.txt`.
- Never bypass git hooks (`--no-verify` is forbidden). If the pre-commit privacy check flags something, change the content.

## Architecture and safety rules

- **All HTTP calls in the CLI go through `cli/internal/coteclient`.** No other CLI package may import `net/http`.
- **Monitor-only hooks never block.** `cote emit` always exits `0`, never writes block, continue or decision payloads to stdout, and uses a 2-second timeout on every network call, so hooks finish within 3 seconds even when the hub is unreachable. One exception, in `control` mode only: `cote ask` gives the hub up to 6 seconds per request, and waits up to 10 minutes for an answer while the owner has a console open.
- **Nodes have no direct collection write rules.** All node writes go through `/api/cote/*` routes that check node identity, workspace scope and revocation.
- **Server time is authoritative.** Ignore client timestamps for ordering and staleness.
- **The dashboard renders data as text only** (`textContent`, `createElement`). Never use `innerHTML` with data.
- **Never weaken or delete a security test to make something pass.** Rule changes need the same review as the rules.

## Repository map

| Path | What it is | Tests |
|---|---|---|
| `server/` | PocketBase pinned in `server/VERSION`; `pb_migrations/` (collections, rules, settings), `pb_hooks/` (routes, cron, admin guard), `pb_public/` (built dashboard) | `cd server && go test ./...` (integration tests in `server/itest/` start a real PocketBase) |
| `cli/` | The `cote` CLI: `cmd/cote` entry point, `internal/cmd` commands, `internal/coteclient` HTTP, `internal/claudecode` hook mapping | `cd cli && go test ./...` |
| `dashboard/` | Dashboard source (plain JavaScript) | `cd dashboard && npm ci && node --test` |
| `adapters/` | Skills for Codex and Antigravity. The Claude Code plugin lives in `cli/internal/claudecode/plugin/` and is embedded in the binary | Covered by CLI tests |
| `scripts/` | Privacy check, pre-commit hook, install and restore tests | `bash scripts/test-*.sh` |
| `docs/` | Guides (`guide/`), reference (`reference/`), agent docs (`agents/`), design records | Check every command and route against the code |

## How to work here

1. Read the relevant guide or design section first. The design lives in [docs/design.md](docs/design.md); versioning and compatibility rules are in [docs/VERSIONING.md](docs/VERSIONING.md).
2. Write the failing test, watch it fail, implement, watch it pass.
3. Keep changes small; one concern per commit. Use [Conventional Commits](https://www.conventionalcommits.org/) (`feat:`, `fix:`, `docs:` …) and sign off (`git commit -s`).
4. Update the docs in the same change when you change a command, flag, route, environment variable or behaviour. The reference pages are [cli.md](docs/reference/cli.md), [api.md](docs/reference/api.md) and [configuration.md](docs/reference/configuration.md).
5. Stop and ask before anything that deploys, tags a release, changes repository settings or needs credentials.
