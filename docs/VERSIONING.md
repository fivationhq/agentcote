# Versioning and Compatibility Policy

AgentCote follows [Semantic Versioning 2.0.0](https://semver.org/) (`MAJOR.MINOR.PATCH`), starting at **`1.0.0`** (git tags `vX.Y.Z`, tracked in [`VERSION`](../VERSION)).

## Compatibility Guarantees

Within a `MAJOR` release line (e.g. `1.x.y`):

- **`cote` CLI:** Existing subcommands, flags, exit codes (`0` success / always `0` for `cote emit`, `1` failure, `2` usage error), and `--json` response field names remain backwards-compatible. New subcommands, optional flags, and additive `--json` fields may be added in `MINOR` releases.
- **`/api/cote/*` HTTP API & event contract:** Existing `/api/cote/*` routes, request parameters, event types, and JSON response fields remain backwards-compatible. Additive fields and new routes may be added in `MINOR` releases.
- **Harness skill & plugin contracts:** The `project-ops` skill interface and Claude Code monitor-only hook contract (exit `0`, 2 s network timeout, fixed reminder JSON on overdue `PostToolUse`) remain backwards-compatible.
- **Server & database migrations:** PocketBase is built from source at the version pinned in [`server/VERSION`](../server/VERSION). SQLite migrations in `server/pb_migrations/` are forward-only; always take a backup and run `bash scripts/restore-rehearsal.sh <backup.zip>` before upgrading across releases.

## Pre-releases and Deprecation

- **Pre-releases:** Release candidates and betas use SemVer pre-release identifiers (`vX.Y.Z-rc.N`, `vX.Y.Z-beta.N`) and are not marked as `latest` on GitHub Releases.
- **Deprecation policy:** Breaking changes require a `MAJOR` version bump and at least one `MINOR` release of deprecation notice in `CHANGELOG.md` and CLI/docs before removal.

## Release & Package Distribution

Every tagged `vX.Y.Z` release is built reproducibly by GoReleaser and published with `SHA256SUMS`:

| Channel | Platforms | Notes |
|---|---|---|
| **GitHub Releases + `SHA256SUMS`** | macOS, Linux, Windows (`amd64`, `arm64`) | Signed/verified checksums |
| **Install scripts (`install.sh`, `install.ps1`)** | macOS, Linux, Windows | Verify SHA-256 against `SHA256SUMS` before installing |
| **Homebrew tap** | macOS, Linux | `brew install farhad-abtahi/tap/cote` |
| **Linux packages (`.deb`, `.rpm`, `.apk`)** | Debian/Ubuntu, Fedora/RHEL, Alpine | Attached to GitHub Releases; ready for optional APT/RPM repository publishing |
| **Docker image (`server/Dockerfile`)** | Linux (`amd64`, `arm64`) | Multistage `golang` → `distroless/static-debian12` |

## Scope Boundary

This repository (`agentcote`) contains the **Apache-2.0 open-source self-hosted core** (server, CLI, dashboard, and harness adapters/skills). Internal planning documents, commercial extensions, and hosted operations are maintained separately outside this repository.
