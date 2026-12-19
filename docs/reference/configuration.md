# Configuration reference

## Hub (server) environment variables

| Variable | Default | Purpose |
|---|---|---|
| `APP_URL` | `http://127.0.0.1:8090` | The hub's public address. Used in setup and enrollment links, and to decide whether password-only login is allowed |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS`, `SMTP_FROM` | none | Optional mail server for email OTP login codes (Authenticator TOTP QR + 8 recovery codes work with zero SMTP) |
| `BACKUP_S3_ENDPOINT`, `BACKUP_S3_BUCKET`, `BACKUP_S3_REGION`, `BACKUP_S3_KEY`, `BACKUP_S3_SECRET` | none | S3-compatible storage for automatic daily backups (14-day retention) |
| `COTE_LOCAL_NO_MFA` | unset | `1` allows password-only owner login. Ignored unless `APP_URL` and `--http` are both loopback; always ignored on Fly.io (`FLY_APP_NAME` set) |
| `COTE_STALE_MIN` | `60` | Minutes without events before a Working session is marked Stale (checked every 5 minutes) |
| `COTE_RETENTION_DAYS` | `90` | Days to keep events, finished owner messages, chat messages and audit logs (pruned daily at 03:00). `0` keeps everything. Project history on the Portfolio page isn't affected |
| `COTE_CHAT_NODE_LIMIT_PER_MIN` | `10` | Chat posts per minute from one node (one harness on one machine) |
| `COTE_CHAT_ROOM_LIMIT_PER_MIN` | `30` | Agent chat posts per minute in one room (owner posts aren't limited) |
| `COTE_VERSION` | the image's `VERSION` | Overrides the version the hub reports at `/api/cote/version` and in the dashboard |
| `COTE_LATEST_CLI_VERSION` | none | Reported as `latest_cli_version` at `/api/cote/version` |
| `COTE_CONSOLE_LOGIN_TTL_SEC` | `60` | Seconds in which a browser sign-in for `cote console` must be completed after you click Approve (1–600) |
| `COTE_QR_LOGIN_TTL_SEC` | `90` | Lifetime of a mobile QR login or pairing code, in seconds (up to 600) |
| `COTE_ENROLL_TTL_SEC` | `600` | Lifetime of an enrollment code, in seconds |
| `COTE_TEST` | unset | `1` enables test-only routes. **Never set this in production** |

The older `HUB_*` names (`HUB_STALE_MIN`, `HUB_LOCAL_NO_MFA`, …) are still read as fallbacks.

Settings in the PocketBase admin UI (`/_/`) are overwritten from these variables when the hub starts.

## CLI environment variables

| Variable | Default | Purpose |
|---|---|---|
| `COTE_STATUS_INTERVAL_MIN` | `5` | Minutes between narrative status reminders inside a session (`1–60`); overrides server-cached workspace/project interval |
| `COTE_HUB_URL` | *(none)* | Hub base URL for zero-config headless/cloud mode (paired with `COTE_AUTH_MODE=proxy` or `COTE_NODE_TOKEN`) |
| `COTE_AUTH_MODE` | *(none)* | Set to `proxy` in Antigravity Remote Agents so Network Secrets inject `X-Cote-Node-Token` without exposing the secret in the container |
| `COTE_NODE_TOKEN` | *(none)* | Revocable `cote_nt_…` node token for headless cloud containers or Linux/GPU servers |
| `COTE_MODE` | `monitor` | Headless mode cap (`monitor` or `control`) |
| `COTE_NO_UPDATE_CHECK` | `0` | Set to `1` to disable the 24-hour cached CLI update check during `cote doctor` |
| `COTE_SECRETS_BACKEND` | Keychain on macOS, file elsewhere | `file` forces `secrets.json` (mode 600) in the config folder |
| `COTE_SKILLS_DIR` | `~/.agents/skills` | Where `setup-harness` installs the skill for Codex and Antigravity |
| `COTE_CLAUDE_PLUGIN_DIR` | the copy built into `cote`, written to `<config dir>/claude-plugin/` | Use a different Claude Code plugin directory (for plugin development) |
| `XDG_CONFIG_HOME`, `XDG_STATE_HOME` | `~/.config`, `~/.local/state` | Base folders for config and state on macOS and Linux |
| `APPDATA`, `LOCALAPPDATA` | Windows defaults | Base folders for config and state on Windows |

## CLI files

| File | Contents |
|---|---|
| `<config>/config.json` | Profiles: hub URL and mode (`monitor`) for each profile, plus the default profile |
| `<config>/rules.yaml` | Workspace rules, first match wins |
| `<config>/secrets.json` | Node credentials, when the file backend is used |
| `<config>/private-terms.txt` | Contributors only: terms the privacy check blocks (see [CONTRIBUTING.md](../../CONTRIBUTING.md)) |
| `<state>/emit-errors.log` | Errors from hook calls, which never interrupt the session |

`<config>` is `~/.config/agentcote` (macOS and Linux) or `%APPDATA%\agentcote` (Windows). `<state>` is `~/.local/state/agentcote` or `%LOCALAPPDATA%\agentcote`. Run `cote reset --dry-run` / `cote reset --yes` to safely remove CLI runtime files and Keychain credentials without touching `private-terms.txt`.

Example `config.json`:

```json
{
  "profiles": {
    "prod": { "hub_url": "https://cote.example.com", "mode_cap": "monitor" }
  },
  "default": "prod"
}
```

`mode_cap` defaults to `monitor` and is only changed locally via `cote mode set control` (never remotely from the hub). Run `cote trust --require-signed` to pin your hub's Ed25519 control-signing public key locally.
