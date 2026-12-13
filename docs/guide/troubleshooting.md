# Troubleshooting

Start with the built-in checks:

```bash
cote doctor          # on the machine: config, rules, hub connection, enrollment, credentials, harness skill
cote doctor --json   # the same, machine-readable
```

On the dashboard, open **Doctor** (`#/doctor`) for the hub's side: SMTP, backups, enrolled harnesses, and counts of nodes and sessions.

## `cote doctor` checks

| Check ID | Fails when | Fix |
|---|---|---|
| `hub_configured` | No hub URL saved | `cote login --url <hub-url>` (or `cote init …`) |
| `hub_reachable` | The hub doesn't answer `/api/health` | Is the hub running? Is the URL right? On Tailscale, is this machine connected? |
| `rules_file` | No `rules.yaml` | `cote rules init --workspace ask` |
| `harness_enrolled` | No node for this harness | `cote enroll --harness <name>`, then approve the code |
| `node_auth` | Stored credentials are rejected (often: the node was revoked) | Enroll again |
| `harness_skill` | The plugin or skill isn't installed | `cote setup-harness --harness <name>` |
| `project_workspace` | The current folder matches no workspace this machine is enrolled in | Add a rule, or enroll the machine in that workspace |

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
| The agent never posts status | The reminder only fires after tool calls, once per interval | Check `COTE_STATUS_INTERVAL_MIN`; post one yourself with `cote status` |
| `setup-harness --harness claude-code` can't find the plugin | Known issue: release archives ship only the `cote` binary, not `adapters/claude-code/plugin` | Run it from a clone of this repo, or set `COTE_CLAUDE_PLUGIN_DIR` to the plugin folder in a clone |
| Everything seems slow | It shouldn't be: hooks time out after 2 seconds | Look in the CLI's local error log in the state folder (`~/.local/state/agentcote/` on Linux and macOS) |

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
- To upgrade PocketBase: change `server/VERSION` and `server/go.mod`, run `go mod verify`, run the full server test suite (`go test ./itest/...` in `server/`), deploy to staging, rehearse a restore, then deploy to production. Details are in [deploy-fly.md](../deploy-fly.md).

Still stuck? Open an issue with the output of `cote doctor --json`, after removing your hub URL if it's private.
