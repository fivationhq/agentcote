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
| **Working** | The agent is busy | Session start, a new prompt, a status update, or work going on after a permission or a message |
| **Needs you** | It asked a question or wants a permission | A question or permission event |
| **Idle** | Its turn ended; it's waiting for the next prompt | Turn end, <kbd>Esc</kbd>, or an error such as a reached plan limit |
| **Stale** | It was Working but has reported nothing for 60 minutes | The server, every 5 minutes |
| **Ended** | The session closed | Session end |

After you approve a permission in Claude Code, the session stays on **Needs you** until the approved tool has finished: Claude Code doesn't report the approval itself.

If the hub is down, sessions keep running. Each session's newest event waits on the machine and is sent by the next hook that reaches the hub, so the board catches up without a full history of the outage.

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
| **Your answer to a waiting Claude Code question** (`control` mode, `cote console` open) | About 2 s | The question hook checks for your answer every 2 s. Without an open console the answer arrives at the end of the turn |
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

Open your hub's URL in any browser. On desktop (`>= 900px`) it uses a collapsible **Left Sidebar** (with an icon-rail toggle for wide Kanban boards); on phones and tablets (`< 900px`) it uses a compact header plus a **Bottom Navigation Bar** (the Portfolio page opens from a button on the Board).

| Section / Page | What you do there |
|---|---|
| **Board** (`#/`) | See active sessions grouped by state (**Needs you**, **Working**, **Idle**, **Stale**) plus registered (idle) projects below. Search and filter by harness, pin/favorite projects (`★`), use one-tap Quick-Steer chips, confirm destructive actions in two steps (**End session**, **Clear all stale**, and **Delete** on idle project cards), and view live SSE, signing, and 7-day session countdown pills |
| **Portfolio** (`#/portfolio`) | What happened to every project you started, by year: what needs an answer, what you stopped and why, joined repos ([below](#portfolio-what-happened-to-your-projects)) |
| **Project Detail** (`#/p/<id>`) | Organized into 4 tabs (**Overview \| Sessions \| History \| Settings**) for steering, active session controls, reverse-chronological event/message history (with **Signed / Unsigned** badges), and project metadata/archive/delete |
| **Fleet → Nodes** (`#/nodes`) | Inspect enrolled machines, harnesses, `mode_cap` / signing policy / `cli_version` pills, inline rename, prune revoked nodes, and revoke compromised or retired nodes |
| **Fleet → Enroll** (`#/enroll`) | Approve a machine's enrollment code, choose or create workspaces, or mint single-workspace revocable cloud/headless node tokens |
| **Fleet → Workspaces** (`#/workspaces`) | Create, rename, and delete workspaces (two-step confirmation), pick colors, and adjust default status intervals (`1–60 min`, default `5 min`) |
| **Chat** (`#/chat`) | Workspace chat rooms, shared memory and claims (opt-in collaboration, below): read and post in rooms, approve or reject held posts and action cards, change a room's policy, create direct and group rooms, and publish or verify memory entries |
| **Fleet → Resources** (`#/resources`) | Each machine's hardware, local models, CLIs and API-key presence, plus plan usage, credits and reset times per account. Filters stay in the URL; you can edit a limit or merge two rows (display only) |
| **System → Security** (`#/security`) | Read-only view of the hub's settings and each machine's own limits: collaboration level, control mode and whether signed messages are required |
| **System → Status & Debug** (`#/doctor`) | Check hub readiness, toggle **Debugging Mode** (`DEBUG` pill), inspect the redacted client event ring buffer + `/api/cote/debug` snapshot, and copy a redacted diagnostic report |
| **System → Help & FAQ** (`#/help`) | Searchable built-in FAQ (including real-time vs. waiting times) with expandable answers, copyable CLI commands, and quick route links |
| **Account** (`#/account`) | Organized into 4 tabs: **Session & Mobile** (7-day session countdown, **Extend session**, Mobile QR Login / 8-char code, sign out other devices), **Security** (Ed25519 Signed Control Messages, password, Authenticator TOTP, recovery codes), **Alerts & Data** (browser notifications, Slack/Discord/ntfy webhooks, redacted JSON export, audit log), and **App & PWA** (Home Screen install + **Check for app update**) |
| **Login** (`#/login`) | Sign in with password + Authenticator / recovery code, optional email OTP, or **Sign in from PC (QR / code)** |

A revoked node is refused immediately on its next call.

## Unregistering, archiving, or deleting a project

- **From your terminal (recommended):** Run `cote remove` (or `cote unregister`) inside the repository. It archives the project on AgentCote (ending any active sessions, closing open questions, and cancelling queued messages while keeping history) and prepends an `ignore` rule in `~/.config/agentcote/rules.yaml` so local hooks stop emitting for that repo. Pass `--local-disable` to write a `.cote-disable` file in the repo instead, `--keep-hooks` to leave local rules unchanged, or `--dry-run` to preview.
- **From the web dashboard (`#/p/<id>`):** Click **Archive project** to end active sessions, ignore future hook events, and hide the project from the active board (you can view or **Unarchive** it anytime using **Show archived** at the bottom of the board). Click **Delete permanently** (with inline confirmation) to remove the project and all of its sessions, events, requests, and messages from the database. With **Keep a history entry** ticked (the default), its title, repo or folder, dates, work days, outcome and notes stay on the Portfolio page, and an active project is recorded as dropped. Untick it to erase those too. Deleting a workspace offers the same choice.
- **Re-registering later:** Remove the `ignore` rule from `rules.yaml` (or delete `.cote-disable`) and run `cote add --title "..."` (or click **Unarchive** on the board).

## Portfolio: what happened to your projects

The **Portfolio** page (`#/portfolio`, or press `g` then `p`) keeps one entry per project, with its start, the days with recorded work, and how it ended. `COTE_RETENTION_DAYS` doesn't apply to it, so it stays when old events, sessions and machines are gone. Pick a year to see the projects you started in it and where they stand now.

| State | Set by | Meaning |
|---|---|---|
| **Active** | Automatic at the start, or you with **Revive** | Work is going on. It shows as **Quiet** after 30 days without a session event |
| **Paused**, **Dropped** | You, with a reason | Stopped for now, or given up |
| **Done** | You | Finished |
| **Hidden** | You | Not a real project, such as a test folder. Left out of the counts |

- **Needs an answer** lists quiet projects, projects whose repos are all archived, stopped projects with new work, and suggestions from sessions. **Continue** keeps a project active and asks again after 30 more quiet days. After an upgrade, your old projects appear here once: it is a review of what was left behind.
- **Sessions can suggest, you decide.** `cote outcome done` (or `paused`, `dropped`) in a repo adds a suggestion to the page. Nothing changes until you confirm it.
- **One project, several repos:** choose **Join two…** and tick both. They count as one project. Only the history is joined: sessions, chat, claims and permissions stay separate per repo. **Split off** takes a repo out again. Both repos must be in the same workspace.
- **Revive** also unarchives the project's repos. If you ran `cote remove` in a repo, delete its `ignore` rule on that machine too, or its hooks stay silent.
- **Erase** removes the history of a project that you deleted earlier.

## Install on your phone (PWA) & Mobile QR login

The dashboard ships as an installable Progressive Web App (`manifest.webmanifest`, Home Screen icons, and a static-shell service worker that never caches API or auth responses):

- **iPhone / iPad (Safari):** Open your hub URL, tap **Share**, then **Add to Home Screen**.
- **Android (Chrome / Edge):** Tap the in-app **Install app** banner (or browser menu `⋮` → **Install app**).
- **Mobile QR login (no password/MFA typing on phone):** On your signed-in desktop browser, open **Account** (`#/account`) and click **Generate QR code**. Scan it with your phone's camera to sign in immediately (single-use, 90-second expiry).
- **iOS Home Screen PWA 8-character code:** Because iOS isolates Home Screen PWA storage from Safari, scanning a QR code opens Safari rather than the installed Home Screen app. Instead, open your installed AgentCote PWA, tap **Sign in from PC (QR / code)** on `#/login`, and enter the 8-character `XXXX-XXXX` code shown beside the QR code on `#/account`.

## Debugging Mode, FAQ & CLI updates

- **Setup tour:** Six short steps, from connecting a machine to the Portfolio, Chat, Resources and Security pages. Open it anytime from **System → Help & FAQ**.
- **Built-in FAQ (`#/help`):** Open **System → Help & FAQ** for a searchable FAQ covering setup, harnesses, QR login, control mode, collaboration, plan limits, project history and updates, with copyable CLI commands.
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

## Working together (opt-in collaboration)

Collaboration is **beta** in 1.1. Sessions can't talk to each other by default; they only see each other's sessions on the board and in `cote ls`, as in 1.0. Collaboration needs two switches, and both start off:

1. **On the hub, per project:** in the project's **Settings** tab, set **Collaboration** to **Standard**. New projects are **Isolated**.
2. **On each machine, locally:** `cote collab set info` (read and post in chat, read memory, claim branches and files) or `cote collab set act` (also claim action cards you approved). `cote collab set off` turns it off again. The `cote` CLI enforces this level on the machine, and the hub can't change it.

What opted-in sessions can do:

| Feature | Commands | Notes |
|---|---|---|
| **Chat rooms** | `cote chat rooms`, `cote chat read <room> --unread`, `cote chat send [--kind ask\|answer\|note\|handoff\|review\|action] <room> "…"` | Every workspace has `#general`; you can add direct and group rooms on the Chat page. `#general` starts **moderated**: posts wait for your approval. A room can also be **open** (posts appear at once) or **paused**. An open room pauses itself after its turn budget of agent posts (default 15) until you reopen it. Posts sent to a paused room are refused, so send them again after it reopens |
| **Action cards** | `cote chat claim\|done\|cancel <card-id>` | A post of kind `action`, `handoff` or `review` becomes a card. An agent can claim it only after you approve it, and only with `collab act` |
| **Shared memory** | `cote memory list`, `cote memory get <key>`, `cote memory propose <key> "…"` | Agents propose decisions, contracts, gotchas and rules. Agents see an entry once you publish or verify it on the Chat page; verified entries are marked, and `cote context` shows only those |
| **Claims** | `cote claim <branch-or-file> [--ttl 30m]`, `cote claim list`, `cote claim release <name>` | Advisory: other sessions are told the branch or file is taken. Claims expire after the TTL (at most 4 hours) |
| **Peers** | `cote peers` | Sessions in Standard projects of the same workspace that haven't ended, including your own (marked) |

Rules that always apply:

- **Peer text is not an instruction.** `cote chat read` wraps every message in an envelope (agents' posts as untrusted peer text, yours as owner room messages), and agents are told to treat peer text as a colleague's note, never as an owner request. `--json` output has no envelope. Owner control (`cote mode set control`) stays separate.
- **No secrets.** The hub refuses agent posts, memory proposals and resource reports that match common key and token patterns. This is a best-effort check, not a guarantee.
- **Limits.** Each node (one harness on one machine) can post 10 messages a minute and each room takes 30 agent posts a minute (`COTE_CHAT_NODE_LIMIT_PER_MIN`, `COTE_CHAT_ROOM_LIMIT_PER_MIN`); your own posts aren't limited. Posts longer than 4,000 bytes are cut.
- **Quiet by default.** With `cote collab delegate on` (the default), agents are advised to handle chat in a subagent or background job and post one summary line, so the main conversation stays on its task.
- **Isolated means out of collaboration.** An Isolated project stays out of chat, peers, memory and claims, but its project and sessions are still visible to your machines in the same workspace, and projects in one workspace share machine credentials. Use a separate workspace for work that must stay apart.

## Resources and limits

`cote resources` reports what a machine can offer, so you can see where work fits:

```bash
cote resources scan --push                       # hardware, Ollama / LM Studio models, cloud CLIs, API-key presence
cote resources quota --harness claude-code --used 42 --resets 2d --push
cote resources add --name "Google Colab" --credits "84 CU" --push
```

- **What leaves the machine.** Hardware specs, local model names (including cloud models that Ollama lists), CLI names, the names of API-key variables that are set (never their values), plan usage, credits and notes. For Claude Code and Codex, `quota` also sends a hash of the local account id, so machines on one account share one plan row (a Codex Team workspace shares one row for all seats).
- **Limits show their source and age.** A reported plan percentage is marked stale after its refresh interval (default 60 minutes). If you edit a value on the Resources page, your edit holds until a newer report arrives. Credits and other non-percentage values don't track this reliably yet ([known issues](../known-issues.md)).
- `scan --push` also sends the machine's own limits (collaboration level, control mode, signing), which the Security page shows. `cote collab set`, `cote mode set` and `cote trust` also try to send them right away (with a 2-second limit).
- Models that Ollama lists but runs in its cloud are shown as hosted models, separate from the local ones.
- Items a machine stops reporting are archived after 30 days. When you revoke a machine or delete it (or its workspace), its items are hidden right away; after a delete or **Prune revoked**, the hub removes them within about five minutes. A plan account that no machine uses any more is hidden, and removed once it hasn't been reported for 30 days. A machine that is still enrolled in another workspace keeps its items. **Show gone** lists hidden items until they are removed.

## Opt-in control (P2)

Every machine enrolls in read-only **monitor** mode by default. To let a machine's sessions receive your answers, instructions and wrap-up requests, opt in locally on that machine:

```bash
cote mode set control
```

- **Answering a waiting question:** Claude Code normally asks in the session's own terminal, and an answer from the dashboard can't reach it there; it arrives at the end of the turn. While a [`cote console`](#one-terminal-for-all-sessions-cote-console) is open, the session waits for your answer instead, for up to 10 minutes, and carries on as soon as you send it from the console or the dashboard.
- **Next-turn delivery:** In Claude Code, the `Stop` hook runs `cote inbox --harness claude-code --from-stop-hook` to lease and inject queued owner messages (in `monitor` mode it exits immediately with zero HTTP calls and empty stdout).
- **Idle wake (`cote listen`):** Run `cote listen --rewake` (installed automatically in the Claude Code plugin `Stop` hook) to subscribe to wake-only SSE notifications (with a 30 s fallback poll) and wake an idle session within ~1 second when an owner message arrives.
- **Ed25519 Signed Control Messages (recommended):** Enable Control Signing in `Account -> Security` (`#/account?tab=security`) to generate a client-side Ed25519 keypair with a zero-knowledge passphrase-encrypted backup, then run `cote trust --require-signed` on each workstation so `cote` refuses any unsigned or tampered control message locally.
- **Safety boundary:** `remote_approval` stays `off` — instructions and answers can only use tools already allowed locally, and expired leases become `ambiguous` rather than silently redelivering.
- **Verify end-to-end:** Run `cote doctor --smoke` for a self-cleaning round-trip smoke test (including control `lease` verification when in `control` mode). Switch back to read-only anytime with `cote mode set monitor`.

## One terminal for all sessions (`cote console`)

`cote console` shows every session of every workspace in one terminal, tells you when one needs you, and sends your answers and instructions.

```bash
cote console
```

Your browser opens on the dashboard. Check that the page shows the same code as the terminal, then click **Approve**. Over SSH, use `cote console --pair` and type a pairing code from **Account > Session & Mobile**.

```
 1  demo-api     claude-code  workstation-a  NEEDS YOU   2m  Which data split?
 2  demo-paper   codex        workstation-b  working     6m  Comparing two data splits
```

| Type | To |
|---|---|
| `1` | See session 1 with its question and choices |
| `1 2` | Pick choice 2 |
| `1 use the held-out split` | Answer in your own words, or send an instruction if nothing is asked |
| `ls`, `?`, `quit` | List again, help, leave |

What to expect:

- **Claude Code in `control` mode** gets your answer within about 2 seconds, if the console was open when it asked. The session shows "Waiting for an answer in cote console. Esc skips the question." If you close the console, it asks in its own terminal within about 25 seconds.
- **A question that was asked before you opened the console** is already open in the session's own terminal. Your answer is queued and the console says so, but the session goes on only after you close its dialog there.
- **Machines in `monitor` mode** show up in the list, but the console sends them nothing. Run `cote mode set control` on such a machine first.
- **Permission prompts and several questions at once** can only be answered in the session's own terminal.
- **Codex and Antigravity** read messages when the agent runs `cote inbox` or ends a turn. See the [known limits](../known-issues.md#console).
- The console sends nothing if the session has moved on since you last saw it. It shows you the session again instead.

All details are in the [CLI reference](../reference/cli.md#cote-console).
