# Troubleshooting

Start with the built-in checks:

```bash
cote doctor          # on the machine: config, rules, hub connection, enrollment, credentials, harness skill
cote doctor --json   # the same, machine-readable
```

On the dashboard, open **Status** (`#/doctor`) for the hub's side: SMTP, backups, enrolled harnesses, and counts of nodes and sessions.

## `cote doctor` checks

Required checks fail `cote doctor` (exit code 1); optional checks report warnings without failing overall readiness.

| Check ID | Level | Fails when | Fix |
|---|---|---|---|
| `hub_configured` | Required | No hub URL saved | `cote login --url <hub-url>` (or `cote init …`) |
| `hub_reachable` | Required | The hub doesn't answer `/api/health` | Is the hub running? Is the URL right? On Tailscale, is this machine connected? |
| `rules_file` | Required | No `rules.yaml` | `cote rules init --workspace ask` |
| `harness_enrolled` | Required | No node for this harness | `cote enroll --harness <name>`, then approve the code |
| `node_auth` | Required | Stored credentials are rejected (often: the node was revoked) | Enroll again |
| `harness_skill` | Optional | The plugin or skill isn't installed | `cote setup-harness --harness <name>` |
| `project_workspace` | Optional | The current folder matches no workspace this machine is enrolled in | Add a rule, or enroll the machine in that workspace |

## Common problems

| Symptom | Likely cause | What to do |
|---|---|---|
| Setup page says `smtp_required` | Email-code login is on (any non-loopback setup, or Docker) and SMTP isn't configured | Set `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS`, `SMTP_FROM` and restart |
| Setup page says `smtp_failed` | SMTP is set but the test email couldn't be sent | Check host, port, user and password, and that the sender address is allowed by your provider |
| Docker: password-only login doesn't work | By design, Docker always requires the email code | Configure SMTP, or use the native binary for a local trial |
| The setup link says `invalid_token` or `already_initialized` | The link was used, or an owner already exists | Log in normally at `#/login` |
| Enrollment code rejected | Typo, expired (10 min), or locked after 5 wrong tries | Run `cote enroll` again for a fresh code |
| `too_many_pending_enrollments` | Too many unapproved codes are waiting | Approve or let them expire, then retry |
| A session never shows up | The harness integration isn't installed, or the project isn't registered | `cote doctor`, then `cote add` in the project folder |
| A session shows **Stale** but it's fine | It worked for over 60 minutes without any event | Normal for long silent runs. Raise `COTE_STALE_MIN` on the server if that's common for you |
| Codex or Antigravity sessions show no state changes | These harnesses report through the skill (`cote status`), not hooks, in P0 | Expected. Full hook support is planned (P3) |
| Codex fails with `DNS resolution failed`, `Keychain Error 44`, or `rules.yaml` write denied | Codex's default sandbox blocks outbound network, macOS Keychain IPC (`SecurityServer`), and writes outside the repo | In local Codex CLI, request/approve **escalated (unsandboxed)** execution for `cote` commands (or run `cote add` from your regular Terminal). Cloud sessions (Claude, Antigravity, Codex) and Cowork are untested / not yet supported |
| The agent never posts status | The reminder only fires after tool calls, once per interval | Check `COTE_STATUS_INTERVAL_MIN`; post one yourself with `cote status` |
| Everything seems slow | It shouldn't be: hooks time out after 2 seconds | Look in the CLI's local error log in the state folder (`~/.local/state/agentcote/` on Linux and macOS) |

## Cloud sessions (untested)

Cloud-hosted sessions of Claude, Antigravity, and Codex (as well as Cowork) are **untested and not yet supported**. Because cloud sandboxes are ephemeral containers with restricted networking, using `cote` from one would require:

1. A publicly reachable HTTPS hub URL (e.g. Fly.io, not `localhost`) allowed by the sandbox's outbound egress policy.
2. The Linux `cote` binary installed in the container's startup script (`install.sh`).
3. File-backed credentials (`COTE_SECRETS_BACKEND=file`) with `~/.config/agentcote/{config.json,rules.yaml,secrets.json}` injected as secrets.
4. A persistent, pre-enrolled node identity across ephemeral container runs (planned for P3 alongside headless Linux/GPU server nodes).

## Where things live

| What | macOS / Linux | Windows |
|---|---|---|
| Config (`config.json`, `rules.yaml`) | `~/.config/agentcote/` (or `$XDG_CONFIG_HOME/agentcote`) | `%APPDATA%\agentcote\` |
| Credentials | macOS Keychain; Linux `secrets.json` in the config folder | `secrets.json` in the config folder |
| State (reminder timers, error log) | `~/.local/state/agentcote/` (or `$XDG_STATE_HOME/agentcote`) | `%LOCALAPPDATA%\agentcote\` |
| Hub data | `server/pb_data/`, the Docker volume `pb_data`, or the Fly volume | |

## Backups and upgrades

- Backups to S3-compatible storage run automatically when `BACKUP_S3_*` is set.
- Prove that a backup restores: `scripts/restore-rehearsal.sh <backup.zip>`.
- To upgrade PocketBase: change `server/VERSION` and `server/go.mod`, run `go mod verify`, run the full server test suite (`cd server && go test ./...`), deploy to staging, rehearse a restore, then deploy to production. Details are in [deploy-fly.md](../deploy-fly.md).

## Clean reset or switching hubs

To clear local CLI config, enrolled node credentials (macOS Keychain or `secrets.json`), and session state — for example when moving from a localhost trial to Fly.io or Docker — run:

```bash
cote reset --dry-run   # preview what will be removed
cote reset --yes       # remove config, rules, credentials, and state
```

Use `--keep-rules` to preserve `rules.yaml`, `--profile <name>` to remove only one profile, or `--skills` to also remove installed harness skills and the Claude Code plugin. `cote reset` never touches `private-terms.txt` or any server `pb_data/` directory.

Still stuck? Open an issue with the output of `cote doctor --json`, after removing your hub URL if it's private.
