<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-on-dark.svg">
    <img src="docs/assets/logo.svg" alt="AgentCote logo: a Persian dovecote with a pigeon flying home" width="112">
  </picture>
</p>

# AgentCote

[![Release](https://img.shields.io/github/v/release/fivationhq/agentcote?color=2F8F74)](https://github.com/fivationhq/agentcote/releases/latest)
[![CI](https://github.com/fivationhq/agentcote/actions/workflows/ci.yml/badge.svg)](https://github.com/fivationhq/agentcote/actions/workflows/ci.yml)
[![License: Apache-2.0](https://img.shields.io/badge/License-Apache_2.0-2F8F74.svg)](LICENSE)
[![Go 1.27+](https://img.shields.io/badge/Go-1.27+-1F2A37.svg)](cli/go.mod)
[![Self-hosted](https://img.shields.io/badge/Self--hosted-Zero_vendor_logins-2563EB.svg)](#why-agentcote)

**One self-hosted dashboard for all your coding agents at once.**

- **Several harnesses side by side.** Claude Code, Codex and Antigravity sessions report to the same board.
- **Any model, any account.** Run local open models (Ollama, vLLM, LM Studio) with no subscription, or mix accounts and subscriptions across agents. The hub never holds your vendor logins.
- **Every machine in one place.** Laptop, desktop, GPU server and cloud containers all report to one hub you own.
- **Steer from your phone.** See which session needs you and queue an answer or its next instruction, optionally with signed control messages.
- **Let sessions work together, if you choose.** Opted-in sessions share a chat room, notes you have verified and short claims on branches or files, and you can see which machines, local models and plan limits are free.

AgentCote is a small hub you run yourself. Each agent session checks in to it, the way a homing pigeon returns to its cote, and reports its project, whether it's working, idle or waiting for you, and a short status. Sessions are grouped into **workspaces**, for example one per client plus your personal work.

<p align="center">
  <img src="docs/assets/demo.gif" alt="Demo: an agent on a MacBook asks a question, the owner answers it from a phone, and the signed answer reaches the agent, which carries on; the last frame shows the Portfolio page" width="360" />
</p>

### Try it in a minute

No vendor accounts or API keys needed. From a clone of this repo, with Docker running:

```bash
docker compose -f docker-compose.demo.yml up -d --build agentcote-demo
docker compose -f docker-compose.demo.yml logs agentcote-demo | grep "SETUP LINK:"
```

Open the setup link, create your owner account, and explore the board. To watch a simulated agent answer your replies, follow the steps at the top of [docker-compose.demo.yml](docker-compose.demo.yml).

<details>
<summary>More screenshots: desktop and phone</summary>

![Desktop board: eight sessions across the Acme, Globex and Personal workspaces in Needs you, Working, Idle and Stale columns, with signed control active](docs/assets/hero.jpg)

![Nodes: five nodes on four machines running Claude Code, Codex and Antigravity, including a monitor-only GPU server running a local model](docs/assets/nodes.jpg)

![Project history: a question from the agent, the owner's signed answer, and the agent's next status](docs/assets/history.jpg)

![Portfolio: twelve projects started this year, two that need an answer, and two stopped projects with the reason and a Revive button](docs/assets/portfolio.jpg)

<p align="center">
  <img src="docs/assets/hero-mobile.jpg" alt="Phone: the board with workspace filters and the bottom tab bar" width="250" />
  <img src="docs/assets/mobile-needs-you.jpg" alt="Phone: a question with answer buttons and a permission request, both waiting for the owner" width="250" />
  <img src="docs/assets/mobile-steer.jpg" alt="Phone: steering an idle session with quick prompts and a typed instruction" width="250" />
</p>

All screenshots use made-up demo data.

</details>

| Capability | Status |
|---|---|
| **Monitor**: live board of every session, its state and latest status | ✅ Available |
| **Workspaces**: separate clients, roles and personal work, assigned automatically by folder or git remote | ✅ Available |
| **Control**: queue answers and instructions for a session's next turn, from the dashboard or a terminal | ✅ Available, **opt-in per machine** |
| **Console**: see, answer and steer every session from one terminal (`cote console`). While it's open, your answer goes straight to a Claude Code session that is waiting at a question | ✅ Available, **opt-in per machine** |
| **Collaborate**: chat rooms, verified notes and claims on branches or files, shared between sessions | 🧪 Beta, **opt-in per project and machine** |
| **Resources**: each machine's hardware and local models, and each plan's usage and reset time | ✅ Available |
| **Portfolio**: every project you started, by year, and how it ended | ✅ Available |

### Supported harnesses & environments

| Harness / environment | Status | Notes |
|---|---|---|
| **Claude Code** (local CLI / desktop / **local models**) | ✅ Full support | Automatic lifecycle hooks + opt-in Stop-hook delivery (`cote mode set control`). Works identically with Ollama, vLLM, LM Studio, or custom proxies where Anthropic remote control is unavailable |
| **Antigravity** (local & Remote Agents / Cloud) | ✅ Full support | Native `hooks.json` adapter (`SessionStart`, `PreToolUse`, `PreInvocation`, `Stop` for control) + zero-exposure Network Secrets proxy auth (`COTE_AUTH_MODE=proxy`) |
| **Codex CLI** (local macOS / Linux / Windows / **local models**) | ⚠️ Supported (local CLI, escalated `cote`) | Skill-driven (`project-ops`); works with cloud OpenAI **or** local OpenAI-compatible endpoints (Ollama/vLLM/LM Studio) where vendor remote control doesn't work. Approve unsandboxed/escalated execution for `cote` commands |
| **Cloud containers & headless Linux/GPU** (VPS, CI, Docker sandboxes) | ✅ Supported (headless token) | Generate a revocable `cote_nt_…` node token on `Fleet → Enroll` and set `COTE_HUB_URL` + `COTE_NODE_TOKEN` (requires outbound HTTPS egress to your hub; isolated no-network Cowork sandboxes remain unsupported) |

### Choose your scenario

| Scenario | Hub placement | How harnesses connect |
|---|---|---|
| **1. Single laptop, one harness** | Local binary or Docker (`127.0.0.1:8090`), or Fly.io for phone access | `cote init --url <hub> --harness <name>` once + `cote add` |
| **2. Single host, multiple harnesses** | Same hub | Run `cote init` once per harness (`claude-code`, `antigravity`, `codex`) — all share `rules.yaml` and report to one board |
| **3. Multi-host (laptop + desktop + Linux/GPU VPS + cloud)** | Fly.io (public HTTPS), Docker + Tailscale (zero open ports), or VPS behind HTTPS | Workstations use `cote init`; headless VPS/cloud uses revocable `cote_nt_…` tokens (`COTE_HUB_URL` + `COTE_NODE_TOKEN`). Use `cote context` when moving between machines |
| **4. Local models (Ollama, vLLM, LM Studio, custom proxy)** | Local, Tailscale, or Fly.io | Same `cote init` — works identically because hooks and `cote` never rely on vendor cloud accounts or vendor remote-control servers |
| **5. Docker Sandbox (instant demo or isolated dev)** | Local Docker Compose | **Zero-key UI Demo:** `docker compose -f docker-compose.demo.yml up --build`<br>**Real Agent Sandbox (Claude Code + Codex + local Ollama):** `docker compose -f docker-compose.sandbox.yml up --build` (see [sandbox/README.md](sandbox/README.md)) |

## Why AgentCote

Running one coding agent is easy to follow. Running ten is not. Once you have sessions spread across a desktop, a laptop and a GPU server, in different harnesses and for different clients:

- **You lose track.** Which session is blocked on a question? Which finished an hour ago? Which has gone quiet?
- **Every harness has its own remote view.** Each needs its own account, works only for its own sessions, and lives in its own app.
- **Work and personal projects blur together** in the same terminal tabs and the same notifications.
- **Handing work between machines is manual.** You reread logs to remember where a project stood.

AgentCote solves this with the least machinery that works: hooks you already have in each harness, one CLI, and one PocketBase server you own.

**Design principles**

| Principle | What it means |
|---|---|
| **Your hub, your data** | Self-hosted on your Mac, a homelab box, Docker or Fly.io. No third-party service sees your projects |
| **No vendor credentials** | The hub never holds your Anthropic, OpenAI or Google logins. Each machine enrolls once with a short code you approve |
| **Never in the agent's way** | Reporting can't slow or break a session: every call times out in 2 s and fails silently if the hub is down |
| **Harness-agnostic** | It works through each harness's own hooks and skills, including with local models, not through vendor remote-control features |
| **Least privilege** | Enrolled machines can only report about their own workspace. They can't read other workspaces, and they can only reach other sessions through collaboration, which needs the project set to Standard and the machine opted in with `cote collab` |
| **You choose how much control** | Each machine is monitor-only unless you switch it to control locally. Remote approval of risky actions stays off by default |

### How AgentCote compares

The closest project we know of is [Multica](https://github.com/multica-ai/multica), but the two are built for different people:

- **AgentCote is for one person** with several machines, agent tools, subscriptions and clients. You start sessions as you always have, and it shows you all of them in one place. That is its focus today; there is a single owner account.
- **Multica is for teams.** People share a pool of agents, assign issues to them, and review the results together.

| Your situation | With AgentCote | With Multica |
|---|---|---|
| **One person, many sessions** | | |
| You run agents on a laptop, a desktop and a GPU server | Every session you start reports to one board, which shows the ones that need you | The board shows work that Multica starts on your connected computers. We found no automatic tracking of sessions you start yourself |
| You mix tools, subscriptions and local models | One page shows [plan usage per account, hardware and local models](docs/guide/using.md#resources-and-limits). You or your sessions report the usage | [Plan limits](https://multica.ai/docs/daemon-runtimes) are read automatically from four tools, with [token use and cost](https://multica.ai/docs/analytics) per agent |
| You're away and a session has a question | You see it on your phone and queue an answer, if you allowed that on the machine | The question waits on the issue, and [your answer starts the agent again](https://multica.ai/docs/comments) |
| You work for several clients | Each folder or git remote goes to the right workspace by rule | Each workspace has its own members, agents and issues |
| You run several sessions on one codebase | They can [share chat, verified notes and claims](docs/guide/using.md#working-together-opt-in-collaboration) on branches or files (opt-in, beta) | Each run gets its own checkout, and in a [squad](https://multica.ai/docs/squads) a leader agent hands out the work |
| You start more projects than you finish | A [portfolio](docs/guide/using.md#portfolio-what-happened-to-your-projects) shows what you started each year and how it ended. Phases and versions are [planned](#roadmap) | [Projects](https://multica.ai/docs/projects) group issues, with status, dates, progress and Gantt views |
| **A team sharing agents** | | |
| Several people use the same agents | Not supported | [Roles, shared computers and per-agent access](https://multica.ai/docs/team-agent-pool) |
| You want to hand over an issue and review the result | Not its job: you start the sessions | The main use |
| Work should run on a schedule | Not supported | [Autopilots](https://multica.ai/docs/autopilots), on a schedule or from a webhook |

A few facts that may decide it for you:

| | AgentCote | Multica |
|---|---|---|
| **Permission prompts** | Your agent tool asks you, as it did before | [Answered automatically](https://multica.ai/docs/security-model), because agents run unattended |
| **What the server receives** | Mainly project details, session state, short statuses, questions and answers, and the first 200 characters of a permission request. [Full list](docs/guide/security.md#what-the-hub-stores) | Issues, comments, agent settings, and [run logs with tool inputs and output previews](https://multica.ai/docs/daemon-runtimes) |
| **Agent tools** | Claude Code, Codex and Antigravity | 31, including those three |
| **Hosting** | Self-hosted: one server with a built-in database | Their cloud, or self-hosted with PostgreSQL |
| **License** | Apache 2.0 | [Source-available](https://github.com/multica-ai/multica/blob/main/LICENSE): free to use inside your organization, commercial license needed to host it for others |

<sub>Based on Multica's public documentation in December 2026. If something here is out of date, please open an issue.</sub>

## Use cases

| You are… | AgentCote gives you |
|---|---|
| **Running several projects at once** (code, experiments, papers, books) across several agents and harnesses | One board showing each session as *Working*, *Needs you*, *Idle* or *Stale*, with its last status |
| **Away from your desk** | A phone-friendly dashboard: see which session is waiting on a question without opening a laptop |
| **Working across several machines** | Every machine reports to the same hub; `cote context` shows where a project stood when you pick it up elsewhere |
| **Keeping clients or roles separate** | Workspaces (e.g. `Acme`, `Globex`, `Personal`) with automatic assignment by folder or git remote, and a focus filter |
| **Mixing harnesses and local models** | Claude Code, Codex and Antigravity all report to the same board. Claude Code and Antigravity report automatically through native hooks; Codex through the `project-ops` skill. More harnesses plug in through a small, documented contract |
| **Paying for several subscriptions, or none** | Agents on different Claude, OpenAI or Google accounts, or on local open models, all report to the same board. Each agent keeps its own login; the hub never sees it |
| **Running agents unattended** | Sessions that go silent are flagged *Stale*, so a crashed or stuck run doesn't go unnoticed |
| **Keeping many terminals open** | `cote console` lists every session in one terminal, tells you which one needs you, and takes your answer. A Claude Code session in control mode carries on at once |
| **Steering sessions while away** | Queue "then do X" for a session's next turn, without walking back to that machine. An answer from the dashboard alone doesn't free a session that is waiting at a question in its terminal: for that, leave `cote console` open on any computer |
| **Running several agents on one codebase** | Opted-in sessions can ask each other questions in a workspace chat room, read decisions you have verified, and claim a branch or file for a while so they don't collide |
| **Starting more projects than you finish** | The Portfolio page shows what you started each year, what you finished, paused or dropped and why, and which quiet projects may be worth reviving |
| **Juggling plan limits, credits and GPUs** | The Resources page shows each machine's hardware, local models and CLIs, and each account's plan usage and reset time, without storing any keys |

## Features

**Key features**
- **Live board** grouped by workspace: state, goal, latest status and open questions, with search, a harness filter and pinned projects
- **Desktop and phone:** collapsible sidebar on desktop, bottom tab bar and installable PWA on phone, keyboard shortcuts, and a built-in setup tour
- **Local models and custom endpoints:** monitoring and opt-in steering for Claude Code and Codex backed by Ollama, vLLM, LM Studio, llama.cpp or a private proxy
- **Opt-in control:** machines start monitor-only. `cote mode set control` lets you send answers and instructions from the dashboard or `cote console`
- **Signed control messages:** turn on Ed25519 signing and run `cote trust --require-signed`, and the CLI verifies every steering message against your pinned key
- **Opt-in collaboration (beta):** workspace chat rooms (`#general`, direct and group rooms) with moderation, a turn budget and rate limits; shared memory that agents see only after you publish or verify it; advisory claims on branches and files; and action cards that agents may claim only after you approve them. Off by default on every machine and project
- **Portfolio page:** what happened to every project you started, by year: finished, paused or dropped, why, and how many days you worked on it. Sessions can suggest an outcome with `cote outcome`; you decide
- **Resources page:** hardware, local models, cloud CLIs and which providers have an API-key variable set (never the value), per machine, plus plan usage and reset times per account, with the source and age of each limit. Account ids leave a machine only as a hash
- **Security page:** one read-only view of the hub's settings and each machine's local limits (collaboration level, control mode, signing)
- **Version check:** the dashboard shows the hub version, and `cote doctor` tells you when the hub is older than the CLI needs
- **Phone login by QR code:** pair a phone in one scan, without typing your password or second factor on it
- **Alerts:** Slack, Discord, ntfy or generic JSON webhooks when a session needs you, errors or goes stale, plus browser notifications
- **Dark mode, built-in FAQ and redacted diagnostics** (`#/help`, `#/doctor`, `cote debug`)
- One-command machine setup (`cote init`), self-checks (`cote doctor --smoke`, `cote hook-test --two-way`), a checksum-verified updater (`cote update`) and shell completions
- One-command project registration (`cote add`), or `cote scan` to register repos in bulk
- Status reminders every 1 to 60 minutes (default 5), set per workspace or project
- Server-side staleness detection, unaffected by clock skew between machines
- Workspace rules that assign projects by path or git remote
- Owner login with a second factor (authenticator app with recovery codes, or email codes), 7-day sessions, and per-machine credentials you can revoke instantly
- Backups to S3-compatible storage, with a scripted restore rehearsal
- Runs locally, in Docker (optionally behind Tailscale), or on Fly.io

<a id="roadmap"></a>**Roadmap**

Planned, in no fixed order:

- Optional project phases and product versions, updated by your sessions instead of by hand
- Token use, cost and models per project and subscription
- A release guard that asks before costly or public actions
- More harnesses, starting with OpenCode
- Hosting the hub on a Mac behind a zero-trust tunnel
- Web push and WhatsApp alerts
- Per-action approval with a passkey
- Signed binaries and a Homebrew core formula

## How it works

```
 Desktop ─┐                                         ┌─ Phone / laptop browser
 Laptop  ─┼─ harness hooks → cote CLI ──HTTPS──▶  AgentCote hub (PocketBase)
 Server  ─┘   (Claude Code, Codex, Antigravity)      ├─ projects · sessions · events
                                                     └─ dashboard grouped by workspace
```

1. **Hooks** call `cote emit` on session events: start, turn end, questions, permission prompts. That's Claude Code and Antigravity today; harnesses without hooks (like Codex CLI) report through the `project-ops` skill.
2. **The `cote` CLI** adds the project and machine identity, and posts to the hub with a 2-second timeout.
3. **The hub** checks that the machine belongs to the workspace, records the event in server time, and updates the session state.
4. **The dashboard** shows it live via SSE, and a scheduled job marks silent sessions as stale.

### What's immediate vs. scheduled

| Signal / action | Timing | Notes |
|---|---|---|
| **Dashboard live board** | Near-instant (~1 s) | PocketBase realtime SSE (no polling) |
| **Session state changes** (`Working`, `Needs you`, `Idle`, questions, permissions) | Near-instant (~1 s) | Pushed immediately on Claude Code / Antigravity hook events |
| **Waking an idle Claude Code session (`control` mode)** | Near-instant (~1 s) | `cote listen --rewake` over SSE (30 s fallback poll, zero LLM cost while idle) |
| **Your answer to a waiting Claude Code question** (`control` mode, `cote console` open) | About 2 s | Without an open console it arrives at the end of the turn, after the question was answered in the session's own terminal |
| **Antigravity / Codex queued steering pickup** | Next milestone / turn | Pulled when the agent runs `cote inbox` |
| **Narrative `cote status` summary reminder** | Configurable **1–60 min** (default **5 min**) | Set per workspace, per project, or via `COTE_STATUS_INTERVAL_MIN`. `1 min` gives faster written summaries but adds extra agent turns/tokens; `5 min` is recommended for routine runs |
| **Server staleness sweep** | Every **5 min** | Marks silent `Working` sessions `Stale` after 60 min (`COTE_STALE_MIN`) |
| **PWA app update check** | On tab return & every **15 min** | Plus manual **Check for app update** in `Account -> App & PWA` |
| **Owner login session** | **7 days** | Live countdown on Board + 1-tap **Extend session** in `Account -> Session & Mobile` |

## Quick start

You need three things: a hub that your machines can reach, the `cote` CLI on each machine, and one enrollment per machine. The full walkthrough is in [Getting started](docs/guide/getting-started.md).

### 1. Run the hub

| Where | Best for | Login | Guide |
|---|---|---|---|
| **This machine, native binary** | Trying it out | Password only, allowed **only** on `127.0.0.1` | [Local](docs/guide/getting-started.md#option-a-try-it-on-this-machine) |
| **Docker Compose** | A home server or always-on Mac | Password + Authenticator QR (or email OTP) | [Docker](docs/guide/getting-started.md#option-b-docker-compose) |
| **Docker + Tailscale** | Several machines, no open ports | Password + Authenticator QR (or email OTP) | [Tailscale](docs/guide/getting-started.md#option-c-docker-behind-tailscale) |
| **Fly.io** | Public HTTPS with backups | Password + Authenticator QR (or email OTP; no SMTP needed) | [Fly.io](docs/deploy-fly.md) |

Rather not self-host? Join the hosted waitlist at [agentcote.com](https://agentcote.com/?ref=readme).

Fastest trial, from a clone of this repo (needs Go 1.27+):

```bash
cd server && go build -o bin/pocketbase . && cd ..
APP_URL=http://127.0.0.1:8090 COTE_LOCAL_NO_MFA=1 \
  ./server/bin/pocketbase serve --http 127.0.0.1:8090 \
    --dir server/pb_data --migrationsDir server/pb_migrations \
    --hooksDir server/pb_hooks --publicDir server/pb_public
```

Open the `SETUP LINK:` the server prints, create your owner account, and name your workspaces.

### 2. Install the CLI

| Platform | Command |
|---|---|
| macOS / Linux (Homebrew — recommended) | `brew install fivationhq/tap/cote` |
| macOS / Linux (`install.sh` tarball) | `curl -fsSL https://github.com/fivationhq/agentcote/releases/latest/download/install.sh \| sh` |
| Windows PowerShell (`install.ps1`) | `irm https://github.com/fivationhq/agentcote/releases/latest/download/install.ps1 \| iex` |
| From source (macOS / Linux / Windows) | `mkdir -p ~/.local/bin && (cd cli && go build -o ~/.local/bin/cote ./cmd/cote)` |

The installers verify each download against the release's `SHA256SUMS` and refuse a mismatch. Homebrew works from `v1.0.2`, and the install scripts from `v1.0.0`. Building from source works directly from `main`.

### 3. Setting up agent skills & plugins

`cote init` installs the integration for your chosen harness automatically, or you can install or refresh integrations at any time with `cote setup-harness`:

| Harness | Command | What it installs |
|---|---|---|
| **Claude Code** | `cote setup-harness --harness claude-code` | Registers the embedded plugin `agentcote@agentcote-local` (monitor-only hooks + `project-ops` skill). Run `/reload-plugins` in open sessions (or restart Claude Code) to load hooks |
| **Antigravity** | `cote setup-harness --harness antigravity` | Installs native hooks (`~/.gemini/config/hooks.json`) + `~/.agents/skills/project-ops/SKILL.md` |
| **Codex** | `cote setup-harness --harness codex` | Installs `~/.agents/skills/project-ops/SKILL.md` |
| **All harnesses** | `cote setup-harness --harness all` | Installs Claude Code plugin + shared `project-ops` skill |

To disable reporting later: run `cote setup-harness --harness <name> --disable` globally, set `COTE_DISABLED=1` in a shell, or add a `.cote-disable` file in any repository.

### 4. Connect a machine and a project

```bash
cote init --url http://127.0.0.1:8090 --harness claude-code   # prints a code; approve it in the dashboard
cd ~/code/demo-api
cote add --title "Demo API" --goal "Ship the v1 endpoints" --status "Writing tests"
```

That's it. Sessions in that project now appear on the board immediately, and active sessions are reminded every 5 minutes by default (configurable `1–60 min`) to post a short status.

## Everyday commands

| Command | What it does |
|---|---|
| `cote add --title … --goal … --status …` | Register the current folder as a project in its matching workspace (auto-saves its rule) |
| `cote link <subdir>` | Link a parent/multi-repo IDE folder to a nested repo (writes `.cote.yaml`) |
| `cote trust [--require-signed]` | Pin the hub's Ed25519 control-signing public key locally |
| `cote status "<up to 5 lines>"` | Post a status update for the current session |
| `cote outcome done\|paused\|dropped` | Suggest to the owner that this project is finished, paused or abandoned |
| `cote context` | Show this project's goal, status and recent updates (useful when switching machines) |
| `cote projects` | List the projects your enrolled machines can see |
| `cote scan [--register] [dir]` | Find git repos under a folder, show their workspace, optionally register them |
| `cote rules add --match "github.com/acme/*" --workspace Acme [--mode monitor\|control]` | Assign projects to a workspace automatically, with optional per-rule mode override |
| `cote collab set info\|act` | Opt this machine into collaboration (`info`: read and post in chat; `act`: also claim approved action cards). Default `off` |
| `cote chat rooms` / `cote chat read <room> --unread` / `cote chat send <room> "…"` | Use the workspace chat rooms |
| `cote claim <branch-or-file> [--ttl 30m]` / `cote claim list` | Tell other sessions you are working on a branch or file (advisory) |
| `cote resources scan --push` / `cote resources quota --harness … --used … --resets … --push` | Report this machine's resources, or a plan's usage and reset time |
| `cote ls` / `cote watch` | List or live-watch active sessions across workspaces |
| `cote console` | See, answer and steer every session from one terminal. Sign in through your browser |
| `cote owner-login --code XXXX-XXXX` / `cote steer --session <id> --text "…"` | Pair CLI as owner and steer any active session from the terminal |
| `cote doctor [--smoke] [--apply-update]` | Check the CLI setup, credentials, rules, updates, and connection to the hub |
| `cote hook-test [--two-way]` | Validate installed harness hooks, effective mode, and live hub round-trip |
| `cote debug [status\|on\|off\|tail\|clear]` | Toggle or inspect the redacted local CLI debug log |
| `cote update [--check] [--force] [--refresh-hooks]` | Check for or install checksum-verified CLI updates and refresh harness hooks |
| `cote completion <zsh\|bash\|fish>` | Generate shell completion scripts |
| `cote reset [--dry-run] [--yes]` | Safely clean local CLI config, Keychain/file credentials, state cache (and optionally `--skills`) without touching `private-terms.txt` |

All commands and flags are in the [CLI reference](docs/reference/cli.md).

## Documentation

| For people | For agents |
|---|---|
| [Getting started](docs/guide/getting-started.md): hosting, setup, first machine | [Using AgentCote from a session](docs/agents/using-agentcote.md): how and when to report |
| [Using AgentCote](docs/guide/using.md): workspaces, states, the dashboard | [Adding a harness](docs/agents/adding-a-harness.md): the integration contract |
| [Security and privacy](docs/guide/security.md) | [AGENTS.md](AGENTS.md): rules for agents working on this repo |
| [Troubleshooting](docs/guide/troubleshooting.md) | [llms.txt](llms.txt): a machine-readable index |
| [CLI reference](docs/reference/cli.md) · [Configuration](docs/reference/configuration.md) | [HTTP API reference](docs/reference/api.md) |

Design & releases: [known issues](docs/known-issues.md), [design](docs/design.md), [user stories](docs/user-stories.md), [test plan](docs/test-plan.md), [spike results](docs/spikes.md), [versioning policy](docs/VERSIONING.md), [changelog](CHANGELOG.md).

## Repository layout

| Path | Contents |
|---|---|
| `server/` | PocketBase built from source at a pinned version, plus migrations, hooks and the bundled dashboard |
| `cli/` | The `cote` CLI (Go). All network calls live in `cli/internal/coteclient` |
| `dashboard/` | The mobile-first dashboard source (plain JavaScript, no framework) |
| `adapters/` | Skills for Codex and Antigravity (the Claude Code plugin is built into the CLI, in `cli/internal/claudecode/plugin/`) |
| `skills/` | The shared `project-ops` skill |
| `docs/` | Guides, reference and design documents |
| `sandbox/` | Optional multi-agent dev sandbox Dockerfile & instructions (`cote` + Claude Code + Codex + host Ollama/Antigravity) |

## Contributing

Contributions are welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md) first. In short: tests first, no personal data anywhere in the repo, and the privacy pre-commit hook must pass. Security issues go through [SECURITY.md](SECURITY.md), not public issues.

## About the name

A *cote* is a shelter for pigeons. The logo is a Persian dovecote, a *kabootar-khaneh*: the round towers of central Iran where thousands of pigeons come home to roost. AgentCote is that tower for your agent sessions.

The name and logo belong to Fivation AB and aren't covered by the Apache-2.0 license; see [docs/assets/README.md](docs/assets/README.md).

## License

AgentCote is licensed under the [Apache License 2.0](LICENSE). See [NOTICE](NOTICE).

AgentCote is built, maintained, and sponsored by [Fivation AB](https://fivation.com).
