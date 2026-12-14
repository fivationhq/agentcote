<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-on-dark.svg">
    <img src="docs/assets/logo.svg" alt="AgentCote logo: a Persian dovecote with a pigeon flying home" width="112">
  </picture>
</p>

# AgentCote

[![License: Apache-2.0](https://img.shields.io/badge/License-Apache_2.0-2F8F74.svg)](LICENSE)
[![Go 1.27+](https://img.shields.io/badge/Go-1.27+-1F2A37.svg)](cli/go.mod)
[![Self-hosted](https://img.shields.io/badge/Self--hosted-Zero_vendor_logins-2563EB.svg)](#why-agentcote)

**See and steer every coding-agent session you run — including local models — from one place.**

**Running several projects at once, with more than one agent, harness, or local model? AgentCote is for you.**

AgentCote is a small, self-hosted hub. Your agent sessions (**Claude Code**, **Antigravity**, **Codex**, and **local-model setups** using Ollama, vLLM, LM Studio, or custom proxies where vendor remote-control apps don't work) check in to it the way homing pigeons return to their cote. Each one reports its project, whether it's working, idle or waiting for you, and a short status. Sessions are grouped into **workspaces**, for example one per client plus your personal work, and you follow them all from one dashboard — on desktop (Left Sidebar) or phone (installable PWA with Bottom Tab Bar).

![The AgentCote desktop board: left sidebar and 4-column board grouped into Acme, Globex and Personal workspaces, with a question being answered and Ed25519 signing active](docs/assets/hero.jpg)

<details>
<summary>📱 Preview mobile PWA view (Bottom Tab Bar + 1-scan QR login)</summary>

<p align="center">
  <img src="docs/assets/hero-mobile.jpg" alt="AgentCote mobile PWA board with compact header, Needs you card, and 4-tab bottom navigation bar" width="320" />
</p>

</details>

| Capability | Status |
|---|---|
| **Monitor**: live board of every session, its state and latest status | ✅ Available (P0) |
| **Workspaces**: separate clients, roles and personal work, assigned automatically by folder or git remote | ✅ Available (P0) |
| **Control**: answer a session's question and queue instructions for its next turn, from the dashboard | ✅ Available (P2), **opt-in per machine** |

### Supported harnesses & environments

| Harness / environment | Status | Notes |
|---|---|---|
| **Claude Code** (local CLI / desktop / **local models**) | ✅ Full support | Automatic lifecycle hooks + opt-in P2 Stop-hook delivery (`cote mode set control`). Works identically with Ollama, vLLM, LM Studio, or custom proxies where Anthropic remote control is unavailable |
| **Antigravity** (local & Remote Agents / Cloud) | ✅ Full support | Native `hooks.json` adapter (`SessionStart`, `PreToolUse`, `PreInvocation`, `Stop` P2 control) + zero-exposure Network Secrets proxy auth (`COTE_AUTH_MODE=proxy`) |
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
| **Least privilege** | Enrolled machines can only report about their own workspace. They can't read other workspaces or send anything to other sessions |
| **You choose how much control** | Each machine is monitor-only unless you switch it to control locally. Remote approval of risky actions stays off by default |

## Use cases

| You are… | AgentCote gives you |
|---|---|
| **Running several projects at once** (code, experiments, papers, books) across several agents and harnesses | One board showing each session as *Working*, *Needs you*, *Idle* or *Stale*, with its last status |
| **Away from your desk** | A phone-friendly dashboard: see which session is waiting on a question without opening a laptop |
| **Working across several machines** | Every machine reports to the same hub; `cote context` shows where a project stood when you pick it up elsewhere |
| **Keeping clients or roles separate** | Workspaces (e.g. `Acme`, `Globex`, `Personal`) with automatic assignment by folder or git remote, and a focus filter |
| **Mixing harnesses and local models** | Claude Code, Codex and Antigravity all report to the same board. Claude Code and Antigravity report automatically through native hooks; Codex through the `project-ops` skill. More harnesses plug in through a small, documented contract |
| **Running agents unattended** | Sessions that go silent are flagged *Stale*, so a crashed or stuck run doesn't go unnoticed |
| **Unblocking sessions while away** (P2) | Answer a waiting question or queue "then do X" for a session's next turn, without walking back to that machine |

## Features

**Key features**
- **Adaptive desktop & mobile navigation + Interactive Tour:** Collapsible **Left Sidebar** on desktop (`Board`, `Fleet`, `System`, `Account` with live `Needs you` badge + PC keyboard shortcuts `?`), **Bottom Tab Bar** on mobile, 4-tab project detail (`Overview | Sessions | History | Settings` at `#/p/<id>`), 4-tab **Account** (`Session & Mobile | Security | Alerts & Data | App & PWA`), and a built-in 5-step **Quick Tour & Setup Guide** (auto-shown on first empty board, re-openable from `System → Help & FAQ`)
- **Works with local models & custom endpoints:** Full monitoring and opt-in steering for Claude Code and Codex backed by Ollama, vLLM, LM Studio, llama.cpp, or private proxies where official vendor remote control is unavailable
- Live board grouped by workspace, showing state, goal, latest status, open questions, search & harness filter, pin/favorite projects, safe project links/tags, one-tap Quick-Steer chips, inline two-step confirmation for **End session**, **Clear all stale**, and **Delete** on idle registered project cards, and **7-day owner logins** with a live expiration countdown + 1-tap **Extend session**
- **Opt-in P2 control & Ed25519 Signed Control Messages:** machines enroll in read-only `monitor` mode; run `cote mode set control` locally (or override per-repo via `rules.yaml` with `cote rules add --mode monitor|control`). Optionally enable **Ed25519 Signed Control Messages** in `Account -> Security` (with a zero-knowledge passphrase-encrypted backup for mobile/other browsers) and run `cote trust --require-signed` so the CLI verifies every steering message locally against your pinned public key (with explicit **Signed / Unsigned** badges across the board, pending queue, and history; `remote_approval` remains `off`)
- **Mobile QR login & PWA**: pair a phone in one scan from `Account -> Session & Mobile` without typing password/MFA on mobile, plus an 8-character single-use code for iOS Home Screen PWAs and automatic/manual PWA update checks (`sw.js`, reload banner + **Check for app update** in `Account -> App & PWA`)
- **Dark Mode, Built-in FAQ (`#/help`), & Debugging Mode**: automatic/manual dark theme, searchable `#/help` FAQ with copyable commands, and redacted Diagnostics/Debugging mode in `System -> Status & Debug` (`#/doctor`) + `cote debug`
- **Alert Webhooks**: outbound Slack, Discord, ntfy, and generic JSON alerts on `needs_you`, `error`, and `stale` transitions (with one-click Test in `Account -> Alerts & Data`), plus browser notifications & PWA app badge
- One-command machine setup (`cote init`), live self-cleaning diagnostics (`cote doctor --smoke`), two-way hook smoke tests (`cote hook-test --two-way`), checksum-verified self-updater (`cote update`), and shell completions (`cote completion zsh|bash|fish`)
- One-command project registration: `cote add --title … --goal … --status …`, or `cote scan` to find and register repos in bulk
- Configurable narrative status reminders (`1–60 min`, default `5 min`) per workspace, per project, or via `COTE_STATUS_INTERVAL_MIN`; each status is five lines at most
- Staleness detection, server-side, unaffected by clock skew between machines
- Workspace rules that assign projects by path or git remote
- Owner login with a second factor (Authenticator QR code + 8 one-time recovery codes with zero SMTP required, or optional email OTP), 7-day sessions, per-machine credentials you can revoke instantly, and an admin UI blocked from the public internet
- Backups to S3-compatible storage, with a scripted restore rehearsal
- Runs locally, in Docker (optionally behind Tailscale), or on Fly.io

<a id="roadmap"></a>**Roadmap**

| Phase | Adds |
|---|---|
| P1 | Slack notifications; release guard for costly or public actions |
| P2 | Opt-in control: **shipped** (`cote mode set control`, `cote inbox`, `cote listen`, Stop-hook next-turn delivery, dashboard replies & instruction queue) |
| P3 | More harnesses (OpenCode, local-model setups); local Mac hosting with a zero-trust tunnel |
| P4 | Web push and WhatsApp; per-action passkey approval; shared knowledge review |
| P5 | Public release hardening, signed binaries, Homebrew core |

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

The installers verify each download against the release's `SHA256SUMS` and refuse a mismatch. Homebrew and release downloads work from the first tagged release (`v1.0.0`) onwards; building from source works directly from `main`.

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
| `cote context` | Show this project's goal, status and recent updates (useful when switching machines) |
| `cote projects` | List the projects your enrolled machines can see |
| `cote scan [--register] [dir]` | Find git repos under a folder, show their workspace, optionally register them |
| `cote rules add --match "github.com/acme/*" --workspace Acme [--mode monitor\|control]` | Assign projects to a workspace automatically, with optional per-rule mode override |
| `cote ls` / `cote watch` | List or live-watch active sessions across workspaces |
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

Design & releases: [design](docs/design.md), [user stories](docs/user-stories.md), [test plan](docs/test-plan.md), [spike results](docs/spikes.md), [versioning policy](docs/VERSIONING.md), [changelog](CHANGELOG.md).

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
