# Using AgentCote

## The building blocks

| Term | What it is | Created by |
|---|---|---|
| **Owner** | You. The only human account, protected by password + Authenticator QR (or recovery codes / optional email OTP), with 7-day sessions | The one-time setup link |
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

Inside an active session, the integration reminds the agent on a configurable interval (default **5 minutes**, configurable **1–60 minutes** per workspace, per project, or via `COTE_STATUS_INTERVAL_MIN`) to post a short narrative status:

```bash
cote status "Tests for /orders pass. Next: pagination. Blocked on staging DB credentials."
```

Keep it to 5 lines at most: what's done, what's in progress, what's blocking. You can post one yourself at any time.

> **Choosing 1 min vs. 5 min:** Server and CPU load at `1 min` is negligible, but every reminder triggers an extra agent tool turn and adds a summary to the conversation context. Keep the default at **5 min** for routine runs and lower a specific critical project to **1–2 min** only when actively watching it.

## Real-time vs. waiting times

Not everything waits on the status interval — most state changes and wake-ups are already near-instant:

| Signal / action | Timing | How it works |
|---|---|---|
| **Dashboard live updates** | Near-instant (~1 s) | PocketBase realtime SSE stream |
| **State transitions** (`Working`, `Needs you`, `Idle`, questions, permissions) | Near-instant (~1 s) | Pushed immediately by harness lifecycle hooks |
| **Waking an idle Claude Code session (`control` mode)** | Near-instant (~1 s) | `cote listen --rewake` SSE listener with a **30 s** fallback poll (zero LLM tokens while idle) |
| **Antigravity / Codex queued steering pickup** | Next turn / milestone | Delivered when the agent runs `cote inbox` |
| **Narrative `cote status` summary reminder** | **1–60 min** (default **5 min**) | Local `PostToolUse` / `PreInvocation` timer synced from your workspace or project interval |
| **Staleness detection** | Checked every **5 min** | Marks silent `Working` sessions `Stale` after 60 min (`COTE_STALE_MIN`) |
| **PWA app update check** | On tab return & every **15 min** | Shows a reload banner automatically, or check manually in `Account -> App & PWA` |
| **Owner login lifetime** | **7 days** | Live countdown on Board; click **Extend session** in `Account -> Session & Mobile` anytime |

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

- **Zero-config defaults:** If `cote init` enrolls a single workspace, it automatically sets `* -> <workspace>` so sessions work immediately. With multiple workspaces, it keeps `* -> ask` for isolation, and `cote add` automatically saves a rule for each registered repo.
- **Parent / multi-repo IDE folders:** If you open an IDE on a parent folder whose git repo lives in a subfolder (e.g. `handoff/agent-hub`), run `cote link handoff/agent-hub` in the parent folder. It writes `.cote.yaml` (`root: handoff/agent-hub`) so hooks resolve to the nested repo automatically.

Rules are local to each machine. Keep them out of public repositories if the patterns reveal client names.

## The dashboard

Open your hub's URL in any browser. On desktop (`>= 900px`) it uses a collapsible **Left Sidebar** (with an icon-rail toggle for wide Kanban boards); on phones and tablets (`< 900px`) it uses a compact header plus a 4-tab **Bottom Navigation Bar**.

| Section / Page | What you do there |
|---|---|
| **Board** (`#/`) | See active sessions grouped by state (**Needs you**, **Working**, **Idle**, **Stale**) plus registered (idle) projects below. Search and filter by harness, pin/favorite projects (`★`), use one-tap Quick-Steer chips, confirm destructive actions in two steps (**End session**, **Clear all stale**, and **Delete** on idle project cards), and view live SSE, signing, and 7-day session countdown pills |
| **Project Detail** (`#/p/<id>`) | Organized into 4 tabs (**Overview \| Sessions \| History \| Settings**) for steering, active session controls, reverse-chronological event/message history (with **Signed / Unsigned** badges), and project metadata/archive/delete |
| **Fleet → Nodes** (`#/nodes`) | Inspect enrolled machines, harnesses, `mode_cap` / signing policy / `cli_version` pills, inline rename, prune revoked nodes, and revoke compromised or retired nodes |
| **Fleet → Enroll** (`#/enroll`) | Approve a machine's enrollment code, choose or create workspaces, or mint single-workspace revocable cloud/headless node tokens |
| **Fleet → Workspaces** (`#/workspaces`) | Create, rename, and delete workspaces (two-step confirmation), pick colors, and adjust default status intervals (`1–60 min`, default `5 min`) |
| **System → Status & Debug** (`#/doctor`) | Check hub readiness, toggle **Debugging Mode** (`DEBUG` pill), inspect the redacted client event ring buffer + `/api/cote/debug` snapshot, and copy a redacted diagnostic report |
| **System → Help & FAQ** (`#/help`) | Searchable built-in FAQ (including real-time vs. waiting times) with expandable answers, copyable CLI commands, and quick route links |
| **Account** (`#/account`) | Organized into 4 tabs: **Session & Mobile** (7-day session countdown, **Extend session**, Mobile QR Login / 8-char code, sign out other devices), **Security** (Ed25519 Signed Control Messages, password, Authenticator TOTP, recovery codes), **Alerts & Data** (browser notifications, Slack/Discord/ntfy webhooks, redacted JSON export, audit log), and **App & PWA** (Home Screen install + **Check for app update**) |
| **Login** (`#/login`) | Sign in with password + Authenticator / recovery code, optional email OTP, or **Sign in from PC (QR / code)** |

A revoked node is refused immediately on its next call.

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
- **Idle wake (`cote listen`):** Run `cote listen --rewake` (installed automatically in the Claude Code plugin `Stop` hook) to subscribe to wake-only SSE notifications (with a 30 s fallback poll) and wake an idle session within ~1 second when an owner message arrives.
- **Ed25519 Signed Control Messages (recommended):** Enable Control Signing in `Account -> Security` (`#/account?tab=security`) to generate a client-side Ed25519 keypair with a zero-knowledge passphrase-encrypted backup, then run `cote trust --require-signed` on each workstation so `cote` refuses any unsigned or tampered control message locally.
- **Safety boundary:** `remote_approval` stays `off` — instructions and answers can only use tools already allowed locally, and expired leases become `ambiguous` rather than silently redelivering.
- **Verify end-to-end:** Run `cote doctor --smoke` for a self-cleaning round-trip smoke test (including control `lease` verification when in `control` mode). Switch back to read-only anytime with `cote mode set monitor`.
