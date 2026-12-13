# Changelog

All notable changes to AgentCote are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning 2.0.0](https://semver.org/) (see [docs/VERSIONING.md](docs/VERSIONING.md)).

## [Unreleased]

### Added
- **Queued steering message editing & 5-minute default status interval:** Added transactional `POST /api/cote/message/update` (rejects with `409` if already leased/acked), inline **Edit** and **Cancel** controls for queued messages on board cards and `#/p/<id>`, and reduced the default status reminder interval (`COTE_STATUS_INTERVAL_MIN` and new workspace defaults) from 30 minutes to 5 minutes.
- **Project unregister / archive / delete lifecycle:** Added `cote remove` (alias `cote unregister`), `workspace: ignore` rules in `rules.yaml`, `POST /api/cote/project/archive` (ends active sessions, closes open requests, cancels queued messages, ignores passive hook events while preserving history), owner-only `POST /api/cote/project/delete` (atomic cascade wipe), collapsible **Show archived** toggle with one-click **Unarchive** on `#/`, and two-step inline **Delete permanently** on `#/p/<id>`.
- **Phase P2 opt-in control:** Server `messages` collection + lease/ack/cancel/end routes (`POST /api/cote/{message,message/cancel,session/end,lease,ack}`), CLI `cote mode`, `cote inbox` (Stop-hook next-turn delivery with monitor-mode zero-HTTP guardrail and local ID dedup), `cote listen --rewake`, `cote doctor --smoke`, dashboard clickable question replies, inline Steer/Wrap-up controls, delivery status badges, and `#/p/<id>` **Update & Event History** timeline.
- **Account & Security page (`#/account`):** Owner self-service password change (signing out other sessions), safe Authenticator App QR migration (`POST /api/cote/account/totp/{init,confirm}`), and one-time recovery code regeneration (`POST /api/cote/account/totp/recovery-codes`), all with `Cache-Control: no-store`.
- **Harness opt-out & `/reload-plugins` guidance:** Added `cote setup-harness --harness <name> --disable`, `COTE_DISABLED=1` env opt-out, `.cote-disable` per-repo opt-out, and `/reload-plugins` activation tip for already-open Claude Code sessions.
- **Board session deduplication:** Duplicate active sessions sharing the same `(project, node)` collapse into a single card with a `+N session` badge while keeping distinct nodes separate.
- **Authenticator App QR MFA + 8 one-time recovery codes:** Zero-SMTP RFC 6238 TOTP MFA (`server/totp.go`, `server/pb_migrations/3_totp.js`, server-rendered SVG QR via `rsc.io/qr`, `last_used_step` replay protection, 5-attempt per-`mfaId` lockout, and 8 SHA-256-hashed single-use recovery codes with Copy/Download `.txt` on setup). Email OTP via SMTP remains supported as an optional alternative.
- **`cote reset` CLI command:** Safely removes local CLI config (`config.json`), workspace rules (`rules.yaml`, optional `--keep-rules`), enrolled node credentials (macOS Keychain / `secrets.json`), session state cache, and optionally installed harness skills/plugins (`--skills`), with `--dry-run`, `--profile`, and non-interactive `--yes` safeguards while never touching `private-terms.txt`.

## [1.0.0]

### Added
- **Self-hosted PocketBase server (`server/`):** Pinned PocketBase `v0.43.1` build from source with forward-only JS migrations, strict node-least-privilege collection rules, mandatory owner MFA (password + email OTP; optional loopback-only `COTE_LOCAL_NO_MFA=1`), one-time owner bootstrap with starter workspaces, per-workspace node enrollment with atomic workspace creation and immediate revocation, event ingest with 4 KB payload truncation and server-authoritative timestamps, staleness cron, owner readiness endpoint (`GET /api/cote/status`), and public-edge admin guard.
- **`cote` CLI (`cli/`):** Monitor-only Go binary with 2 s network timeouts isolated to `cli/internal/coteclient`; `init`, `login`, `enroll`, `setup-harness`, `rules`, `add`, `scan`, `projects`, `context`, `status`, `emit`, `doctor`, and `help` commands; macOS Keychain and mode-`0600` file credential storage.
- **Harness integrations (`adapters/`, `skills/`):** Embedded Claude Code monitor-only plugin (hooks + `project-ops` skill) and `project-ops` skill for Codex and Antigravity.
- **Mobile-first dashboard (`dashboard/`):** Vanilla JS SPA with zero `innerHTML` data sinks, workspace focus filter, live realtime board, enrollment approval, project detail, node management, workspace management, and server readiness status.
- **Deployment & distribution:** `docker-compose.yml`, `docker-compose.tailscale.yml`, Fly.io staging/production config (`server/fly.toml`, `docs/deploy-fly.md`), backup restore rehearsal (`scripts/restore-rehearsal.sh`), checksum-verifying installers (`install.sh`, `install.ps1`), and GoReleaser multi-OS/Linux package config (`.goreleaser.yaml`).
