# Agent Hub

A self-hosted, monitor-only hub where coding-agent sessions running on enrolled machines report their project, state, status, and open questions to a mobile-friendly dashboard grouped by workspace.

## Architecture

- **Server (`server/`):** Stock PocketBase built from source at a pinned version, with JS migrations for collections/access rules and `pb_hooks` for one-time owner setup, per-workspace node enrollment, event ingest, and staleness detection.
- **CLI (`cli/`):** A Go `hub` binary that enrolls machines, registers projects, and emits session events from harness hooks.
- **Adapters (`adapters/`):** Harness integrations such as the Claude Code plugin (monitor-only hooks and `project-ops` skill).
- **Dashboard (`dashboard/`):** Static SPA served from `pb_public`, authenticated as the hub owner with mandatory MFA (password + email OTP).

## Design Principles

- **Monitor-only in P0:** Hooks always exit `0`, never inject or block tool execution, and bound all network calls to 2 seconds.
- **Least-privilege nodes:** Enrolled nodes have no direct write access to collections; all writes pass through `/api/hub/*` routes that enforce workspace scope and revocation checks.
- **Privacy-first:** No vendor or model credentials are stored on the hub. Pre-commit and CI guardrails prevent personal terms and secrets from entering the repository.

## Quick Start (CLI)

Install the `hub` CLI (checksum-verified):

- **macOS / Linux:**
  ```sh
  curl -fsSL https://github.com/example-org/agent-hub/releases/latest/download/install.sh | sh
  ```
- **Windows (PowerShell):**
  ```powershell
  irm https://github.com/example-org/agent-hub/releases/latest/download/install.ps1 | iex
  ```

Run one-command setup for your harness (`claude-code`, `antigravity`, or `codex`):

```sh
hub init --hub https://hub.example.com --harness claude-code
```

Then register any project directory:

```sh
hub add --title "Demo API" --goal "Demo service" --status "Initial setup"
```

## Development Setup

Install the pre-commit hook before committing:

```bash
cp scripts/pre-commit .git/hooks/pre-commit
chmod +x .git/hooks/pre-commit
```

Create a private terms file outside the repository (default `~/.config/agent-hub/private-terms.txt`, or set `AGENT_HUB_PRIVATE_TERMS`) containing any personal terms to guard against, one per line.

## License

Licensed under the [Apache License 2.0](LICENSE).
