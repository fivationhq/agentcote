# Troubleshooting

Start with the built-in checks:

```bash
cote doctor             # on the machine: config, rules, hub connection, enrollment, credentials, harness skill
cote doctor --smoke     # self-cleaning live round-trip smoke test
cote hook-test --two-way # validate harness hooks, effective mode, and live /api/cote/me latency
cote doctor --json      # machine-readable checklist
```

On the dashboard, open **Status** (`#/doctor`) for the hub's side (SMTP, backups, enrolled harnesses, counts, and **Debugging Mode**) or **Help** (`#/help`) for the searchable built-in FAQ.

## Debugging Mode (dashboard + CLI)

When diagnosing SSE disconnects, hook delivery, or QR login issues:

1. **Dashboard (`#/doctor`):** Toggle **Debugging Mode** on. A `DEBUG` pill appears in the top bar while a 100-entry redacted ring buffer records route changes, SSE events, and API/QR errors alongside a live `/api/cote/debug` hub snapshot. Click **Copy redacted report** to share diagnostics safely without leaking tokens or message bodies.
2. **CLI (`cote debug`):** Run `cote debug on`, reproduce the issue, then inspect `cote debug tail` (stored at mode `0600`, auto-trimmed at 256 KB, with Bearer tokens, `cote_nt_…`, passwords, and secrets redacted). Turn it off when done with `cote debug off` (or wipe with `cote debug clear`).

## Mobile QR login & iOS Home Screen PWA

- QR login codes expire after **90 seconds** and are single-use. If a scan says invalid or expired, generate a fresh code on `#/account`.
- On **iOS**, scanning a QR code with the Camera app opens Safari rather than an installed Home Screen PWA (which has isolated storage). Open the Home Screen app directly, tap **Sign in from PC (QR / code)** on `#/login`, and type the 8-character `XXXX-XXXX` code shown on `#/account`.

## Updating the CLI (`cote update`)

- Run `cote update --check` (or `--json`) to check for a newer release without modifying your binary.
- Run `cote update` to install a checksum-verified release and refresh all installed harness hooks/skills automatically (or `cote update --refresh-hooks` to refresh hooks without downloading a binary).
- For private repositories or GitHub API rate limits, set `GITHUB_TOKEN` (sent only to `api.github.com` / `github.com`). If installed via Homebrew, run `brew upgrade fivationhq/tap/cote`.

## `cote doctor` checks

Required checks fail `cote doctor` (exit code 1); optional checks report warnings without failing overall readiness.

| Check ID | Level | Fails when | Fix |
|---|---|---|---|
| `hub_configured` | Required | No hub URL saved | `cote login --url <hub-url>` (or `cote init …`) |
| `hub_reachable` | Required | The hub doesn't answer `/api/health` | Is the hub running? Is the URL right? On Tailscale, is this machine connected? |
| `rules_file` | Required | No `rules.yaml` | `cote rules init --workspace ask` |
| `harness_enrolled` | Required | No node for this harness | `cote enroll --harness <name>`, then approve the code |
| `node_auth` | Required | Stored credentials are rejected (often: the node was revoked) | Enroll again |
| `hub_version` | Optional | The hub is older than this CLI needs (1.1.0). Not run for headless (`COTE_HUB_URL`) setups | Upgrade the hub deployment, or install a CLI that matches the hub |
| `harness_skill` | Optional | The plugin or skill isn't installed | `cote setup-harness --harness <name>` |
| `project_workspace` | Optional | The current folder matches no workspace this machine is enrolled in | Add a rule, or enroll the machine in that workspace |

## Common problems

| Symptom | Likely cause | What to do |
|---|---|---|
| Setup page says `smtp_required` | You chose Email OTP MFA without configuring SMTP | Switch to **Authenticator App (QR code)** on the setup screen (zero SMTP needed), or set `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS`, `SMTP_FROM` and restart |
| Setup page says `smtp_failed` | SMTP is set but the test email couldn't be sent | Check host, port, user and password, and that the sender address is allowed by your provider (or use Authenticator App QR instead) |
| Docker: password-only login doesn't work | By design, Docker always requires MFA (Authenticator QR or email OTP) | Scan the Authenticator QR code on the setup page (zero SMTP required), or run the native binary on `127.0.0.1` with `COTE_LOCAL_NO_MFA=1` for a local trial |
| The setup link says `invalid_token` or `already_initialized` | The link was used, or an owner already exists | Log in normally at `#/login` |
| Enrollment code rejected | Typo, expired (10 min), or locked after 5 wrong tries | Run `cote enroll` again for a fresh code |
| `too_many_pending_enrollments` | Too many unapproved codes are waiting | Approve or let them expire, then retry |
| A session never shows up | The harness integration isn't installed, the project isn't registered, or the IDE is opened on a parent folder above the git repo | Run `cote doctor` (it surfaces dropped hook events from the last 24h), run `cote add` inside the repo, or run `cote link <subdir>` if your IDE workspace is a parent folder |
| A session shows **Stale** but it's fine | It worked for over 60 minutes without any event | Normal for long silent runs. Raise `COTE_STALE_MIN` on the server if that's common for you |
| Antigravity or Claude Code shows no state changes | Hooks not installed or not reloaded | Run `cote setup-harness --harness <name>` and `cote hook-test`; in already-open Claude Code sessions run `/reload-plugins` |
| Codex fails with `DNS resolution failed`, `Keychain Error 44`, or `rules.yaml` write denied | Codex's default sandbox blocks outbound network, macOS Keychain IPC (`SecurityServer`), and writes outside the repo | In local Codex CLI, request/approve **escalated (unsandboxed)** execution for `cote` commands (or run `cote add` from your regular Terminal). Works with both cloud OpenAI and local OpenAI-compatible models (Ollama/vLLM/LM Studio) |
| The agent never posts status | The reminder only fires after tool calls, once per interval (`1–60 min`, default `5 min`) | Check workspace/project interval or `COTE_STATUS_INTERVAL_MIN`; post one yourself with `cote status` |
| A command says the hub does not have this API | The hub is older than the CLI (for example a 1.0.x hub with a 1.1 CLI) | Upgrade the hub. The dashboard sidebar shows the hub version |
| `cote chat` or `cote peers` shows nothing or is refused | Collaboration needs both switches and a live session | Set the project to **Standard** in its Settings tab, run `cote collab set info` on the machine, and run the command from a session that has reported to the hub |
| A chat post doesn't appear, or is refused | The room is moderated (post waits for you) or paused (post is refused with 409), or the post is a card | Approve it on the Chat page, or reopen the room and send it again |
| "the hub is older than this CLI needs for action cards" | The hub is likely a 1.1 beta (`cote doctor` shows its version) | Upgrade the hub deployment to 1.1.0 or newer |
| Many old projects appear under **Needs an answer** on the Portfolio page | Normal after upgrading: it lists every quiet or archived project once | Choose **Continue**, **Pause**, **Drop**, **Done** or **Hide** for each, or leave them |
| `secret_rejected` | The text matched a key or token pattern | Remove it. Keys don't belong in the hub |
| `409 installation_mismatch` from `cote resources` | The node's credentials were copied to another machine | Enroll the second machine on its own, or clear the node's `installation` field in the admin UI |
| The dashboard still shows the old version after a deploy | The page was loaded before the deploy | Reload once, or use **Reload to update** in the banner |
| Everything seems slow | It shouldn't be: hooks time out after 2 seconds | Look in the CLI's local error log in the state folder (`~/.local/state/agentcote/` on Linux and macOS) or run `cote debug on && cote debug tail` |

## Cloud, VPS, and local-model sessions

- **Local models (Ollama, vLLM, LM Studio, llama.cpp, corporate proxies):** AgentCote works identically when Claude Code or Codex uses a local/self-hosted model endpoint where vendor remote-control apps don't work — no special flags are needed because hooks and `cote` talk directly to your hub with zero vendor logins.
- **Headless Linux/GPU VPS & cloud containers:** Mint a single-workspace revocable `cote_nt_…` node token on `Fleet → Enroll` (`#/enroll`) and export `COTE_HUB_URL` + `COTE_NODE_TOKEN` (requires outbound HTTPS egress to your hub).
- **Antigravity Remote Agents / Cloud:** Add your `cote_nt_…` token as a Network Secret header (`X-Cote-Node-Token`) and set `COTE_AUTH_MODE=proxy` so the secret stays outside the container.
- **Isolated no-network sandboxes (e.g. Cowork):** Unsupported because outbound HTTPS to your hub is blocked.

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
