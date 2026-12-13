# Agent Hub

A self-hosted, monitor-only hub where coding-agent sessions running on enrolled machines report their project, state, status, and open questions to a mobile-friendly dashboard grouped by workspace.

## Quick Start (Choose Your Path)

### Path A: Local 60-Second Start (macOS / Linux)

No Docker and no SMTP required when bound strictly to `127.0.0.1`:

```bash
cd server && go build -o bin/pocketbase . && cd ..
APP_URL=http://127.0.0.1:8090 HUB_LOCAL_NO_MFA=1 \
  ./server/bin/pocketbase serve \
    --http 127.0.0.1:8090 \
    --dir server/pb_data \
    --migrationsDir server/pb_migrations \
    --hooksDir server/pb_hooks \
    --publicDir server/pb_public
```

Open the `SETUP LINK:` printed in the terminal to create your owner account and starter workspaces (e.g. `Personal`, `Acme`).

### Path B: Docker Compose (macOS / Linux / Windows / Homelab)

```bash
docker compose up -d --build
docker compose logs agent-hub | grep "SETUP LINK:"
```

Verify health: `curl -fsS http://127.0.0.1:8090/api/health`.

For private multi-machine access over Tailscale with zero open ports:

```bash
TS_AUTHKEY="tskey-auth-..." APP_URL="https://agent-hub.example.ts.net" \
  docker compose -f docker-compose.yml -f docker-compose.tailscale.yml up -d --build
```

> Remove `HUB_LOCAL_NO_MFA` and configure `SMTP_*` whenever exposing the hub beyond `127.0.0.1`.

### Path C: Fly.io (Public HTTPS + Mandatory MFA + S3 Backups)

See [docs/deploy-fly.md](docs/deploy-fly.md) for the complete staging and production setup (`fly launch`, persistent volume `pb_data`, `SMTP_*` / `BACKUP_S3_*` secrets, `fly proxy` admin access, and restore rehearsal).

---

## Install the CLI (`hub`)

**macOS / Linux:**

```bash
curl -fsSL https://raw.githubusercontent.com/<owner>/agent-hub/main/install.sh | sh -s -- --version v0.1.0
```

**Windows (PowerShell):**

```powershell
irm https://raw.githubusercontent.com/<owner>/agent-hub/main/install.ps1 | iex
```

Both installers verify the downloaded binary's SHA-256 against `SHA256SUMS` before installing.

## Connect a Machine in One Command

```bash
hub init --hub http://127.0.0.1:8090 --harness claude-code
```

`hub init` saves your hub URL (in monitor-only mode), creates a starter `rules.yaml` if missing, prints an 8-character enrollment code to approve at `<hub>/#/enroll`, and installs the harness integration.

## Daily Commands

| Command | What it does |
|---|---|
| `hub add --title "..." --goal "..." --status "..."` | Register the current repo/folder as a project in its matched workspace |
| `hub status "<≤5 lines>"` | Post a concise status update for the current session |
| `hub scan` | Discover git repositories and suggest workspace mappings |
| `hub projects` | List registered projects visible to this machine's enrolled nodes |
| `hub context` | Print the resolved workspace, project key, and node for the current directory |
| `hub doctor` | Check local config, credentials, rules, and hub connectivity |

---

## Architecture & Security

- **Server (`server/`):** Stock PocketBase built from source at a pinned version (`server/VERSION`), with JS migrations (`pb_migrations/`) and hooks (`pb_hooks/`) for one-time owner setup, per-workspace node enrollment, event ingest, staleness cron, and public-edge admin blocking.
- **CLI (`cli/`):** Go `hub` binary. All HTTP calls live in `cli/internal/hubclient` with a 2 s timeout; `hub emit` always exits `0` and never blocks agent sessions.
- **Adapters (`adapters/`):** Harness plugins and skills (including Claude Code monitor-only hooks and `project-ops` skill).
- **Dashboard (`dashboard/`):** Static mobile-first SPA served from `server/pb_public/`, built with `createElement` / `textContent` only (no `innerHTML` with data).
- **Least-privilege nodes:** Enrolled nodes have no direct collection write access; all writes go through `/api/hub/*` routes enforcing workspace scope and immediate revocation.

## Development Setup

Install the pre-commit hook before committing:

```bash
cp scripts/pre-commit .git/hooks/pre-commit
chmod +x .git/hooks/pre-commit
```

Create a private terms file outside the repository (default `~/.config/agent-hub/private-terms.txt`, or set `AGENT_HUB_PRIVATE_TERMS`) containing any personal terms to guard against, one per line.

## License

Licensed under the [Apache License 2.0](LICENSE).
