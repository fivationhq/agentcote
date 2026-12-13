# Using AgentCote

## The building blocks

| Term | What it is | Created by |
|---|---|---|
| **Owner** | You. The only human account, protected by password + email code | The one-time setup link |
| **Workspace** | A separate area, such as a client, a team or `Personal`. Projects and machines belong to workspaces | You, in setup or on the dashboard |
| **Node** | One harness on one machine, for one workspace (for example "Claude Code on the laptop, in Acme"). Nodes report; they can't read other workspaces | Enrollment (`cote init` / `cote enroll`), approved by you |
| **Project** | A folder or repository, identified by its git remote (or its path if it has none) | `cote add` or `cote scan --register` |
| **Session** | One run of an agent in a project | Automatically, from the harness's hooks |
| **Event** | Something a session reported: start, turn end, question, status, end | The harness hooks, `cote status` |

One enrollment approval can create nodes for several workspaces at once: tick each workspace that machine may report to.

## Session states

| State | Meaning | Set by |
|---|---|---|
| **Working** | The agent is busy | Session start, or a status update |
| **Needs you** | It asked a question or wants a permission | A question or permission event |
| **Idle** | Its turn ended; it's waiting for the next prompt | Turn end |
| **Stale** | It was Working but has reported nothing for 60 minutes | The server, every 5 minutes |
| **Ended** | The session closed | Session end |

All times are the server's own clock, so a machine with a wrong clock can't make a session look fresh or stale.

## Status updates

Inside a session, the integration reminds the agent every 30 minutes to post a short status. The agent then runs:

```bash
cote status "Tests for /orders pass. Next: pagination. Blocked on staging DB credentials."
```

Keep it to 5 lines at most: what's done, what's in progress, what's blocking. You can post one yourself at any time.

Change the reminder interval on a machine with `COTE_STATUS_INTERVAL_MIN` (5–60). In P0, the per-project `status_interval_min` field is stored on the hub for dashboard display and future server-driven overrides; the local Claude Code reminder reads `COTE_STATUS_INTERVAL_MIN` (default 5 min).

## Workspace rules

Rules decide which workspace a new project belongs to. They live in `rules.yaml` in your config folder (`~/.config/agentcote/` on macOS and Linux, `%APPDATA%\agentcote\` on Windows). The first matching rule wins, and `ask` means "ask me".

```yaml
- match: "github.com/acme/*"      # git remote: host/owner/repo
  workspace: Acme
- match: "*/clients/globex/*"     # local path
  workspace: Globex
- match: "*"
  workspace: ask
```

Manage them with:

```bash
cote rules init --workspace ask          # create a starter file
cote rules add --match "github.com/acme/*" --workspace Acme
cote rules list
```

Remotes are normalized before matching, so `git@github.com:acme/demo-api.git` and `https://github.com/acme/demo-api` both become `github.com/acme/demo-api`.

Rules are local to each machine. Keep them out of public repositories if the patterns reveal client names.

## The dashboard

Open your hub's URL in any browser. It's designed for phones first.

| Page | What you do there |
|---|---|
| Board (`#/`) | See active sessions grouped by state (**Needs you**, **Working**, **Idle**, **Stale**) plus registered projects below. Search and filter by harness, pin/favorite projects (`★`), use one-tap Quick-Steer chips, clear all stale sessions, and watch the live SSE status indicator |
| Enroll (`#/enroll`) | Approve a machine's enrollment code, choose existing workspaces, or create new workspaces on the spot |
| Nodes (`#/nodes`) | Inspect enrolled machines, harnesses, `mode_cap` / `cli_version` pills, inline rename, prune revoked nodes, and revoke compromised or retired nodes |
| Workspaces (`#/workspaces`) | Create, rename, and delete workspaces (two-step confirmation), pick colors, and adjust default status intervals |
| Status (`#/doctor`) | Check hub readiness, toggle **Debugging Mode** (`DEBUG` pill), inspect the redacted client event ring buffer + `/api/cote/debug` snapshot, and copy a redacted diagnostic report |
| Account (`#/account`) | Pair a mobile device via **Mobile QR Login** (or 8-char code), toggle **Dark Mode**, configure & test **Alert Webhooks** (Slack/Discord/ntfy/generic), view MFA & recovery codes, change password, sign out all other devices, export redacted JSON data, and inspect the Recent Audit Log |
| Help (`#/help`) | Searchable built-in FAQ with expandable answers, copyable CLI commands, and quick route links |
| Login (`#/login`) | Sign in with password + Authenticator / recovery code, email OTP, or **Sign in from PC (QR / code)** |

From the board you can also click any project (`#/p/<id>`) or **History** on any session card to edit its title, goal, status, environment (`dev`/`prod`), archive or permanently delete it, send instructions or end active sessions, and inspect the reverse-chronological **Update & Event History** timeline (server-stamped events and owner messages with delivery status). A revoked node is refused immediately on its next call.

## Unregistering, archiving, or deleting a project

- **From your terminal (recommended):** Run `cote remove` (or `cote unregister`) inside the repository. It archives the project on AgentCote (ending any active sessions, closing open questions, and cancelling queued messages while keeping history) and prepends an `ignore` rule in `~/.config/agentcote/rules.yaml` so local hooks stop emitting for that repo. Pass `--local-disable` to write a `.cote-disable` file in the repo instead, `--keep-hooks` to leave local rules unchanged, or `--dry-run` to preview.
- **From the web dashboard (`#/p/<id>`):** Click **Archive project** to end active sessions, ignore future hook events, and hide the project from the active board (you can view or **Unarchive** it anytime using **Show archived** at the bottom of the board). Click **Delete permanently** (with inline confirmation) to wipe the project and all of its sessions, events, requests, and messages from the database.
- **Re-registering later:** Remove the `ignore` rule from `rules.yaml` (or delete `.cote-disable`) and run `cote add --title "..."` (or click **Unarchive** on the board).

## Install on your phone (PWA) & Mobile QR login

The dashboard ships as an installable Progressive Web App (`manifest.webmanifest`, Home Screen icons, and a static-shell service worker that never caches API or auth responses):

- **iPhone / iPad (Safari):** Open your hub URL, tap **Share**, then **Add to Home Screen**.
- **Android (Chrome / Edge):** Tap the in-app **Install app** banner (or browser menu `⋮` → **Install app**).
- **Mobile QR login (no password/MFA typing on phone):** On your signed-in desktop browser, open **Account** (`#/account`) and click **Generate QR code**. Scan it with your phone's camera to sign in immediately (single-use, 90-second expiry).
- **iOS Home Screen PWA 8-character code:** Because iOS isolates Home Screen PWA storage from Safari, scanning a QR code opens Safari rather than the installed Home Screen app. Instead, open your installed AgentCote PWA, tap **Sign in from PC (QR / code)** on `#/login`, and enter the 8-character `XXXX-XXXX` code shown beside the QR code on `#/account`.

## Debugging Mode, FAQ & CLI updates

- **Built-in FAQ (`#/help`):** Click **Help** in the top bar for a searchable FAQ covering setup, harnesses, QR login, control mode, and updates, with copyable CLI commands.
- **Debugging Mode:** Enable in **Status** (`#/doctor`) to activate the live `DEBUG` pill, capture a 100-entry redacted client log (routes, SSE, API/QR errors), inspect `/api/cote/debug`, and copy a redacted diagnostic report. On the CLI side, run `cote debug on`, reproduce the issue, and inspect with `cote debug tail`.
- **Two-way hook check:** Run `cote hook-test --two-way` to verify installed harness hooks, effective `monitor`/`control` mode, and live hub round-trip latency.
- **Keeping `cote` up to date:** Run `cote update --check` to check for new releases (prefers your hub's `/api/cote/version` before GitHub Releases), `cote update` to install checksum-verified binaries and refresh harness hooks, or `cote update --refresh-hooks` to refresh hooks/skills only.

## Moving between machines

On the other machine, in the same project:

```bash
cote context
```

It prints the project's goal, its latest status and recent updates, so you (or your agent) can pick up where things stood. Add `--json` for a machine-readable version.

## Several hubs (profiles)

Every command accepts `--profile <name>`. The default is `prod`. Use a second profile for a staging hub:

```bash
cote login --url https://cote-staging.example.com --profile staging
cote doctor --profile staging
```

## Opt-in control (P2)

Every machine enrolls in read-only **monitor** mode by default. To allow a machine to receive dashboard question replies, queued next-turn instructions, and wrap-up requests, opt in locally on that machine:

```bash
cote mode set control
```

- **Next-turn delivery:** In Claude Code, the `Stop` hook runs `cote inbox --harness claude-code --from-stop-hook` to lease and inject queued owner messages (in `monitor` mode it exits immediately with zero HTTP calls and empty stdout).
- **Idle wake (`cote listen`):** Run `cote listen --rewake` to subscribe to wake-only SSE notifications and exit `2` when an owner message arrives.
- **Safety boundary:** `remote_approval` stays `off` — instructions and answers can only use tools already allowed locally, and expired leases become `ambiguous` rather than silently redelivering.
- **Verify end-to-end:** Run `cote doctor --smoke` for a self-cleaning round-trip smoke test (including control `lease` verification when in `control` mode). Switch back to read-only anytime with `cote mode set monitor`.
