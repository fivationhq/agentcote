# AgentCote — User stories, onboarding and daily use

*Companion to [the design](design.md) · 2026-12-13*

## 1. Who uses it

| Persona | Who | Wants |
|---|---|---|
| **Owner** | The author: 10–20 projects across Acme, Globex, Initech and Personal | One glance at everything, quick decisions from the phone, no leaks between work and personal |
| **Adopter** | A stranger who finds the public repo | Running in under 15 min, on Fly or their own Mac, without trusting anyone's server |
| **Session** (system actor) | An agent in a harness (Claude Code, Codex, Antigravity, OpenCode, Cowork) | Report progress, ask when stuck, receive answers, stay inside guards |

## 2. User stories

Phase = when it ships (design §12). Each story's acceptance check is what "done" means.

### Setup

| # | As a… | I want… | So that… | Acceptance | Phase |
|---|---|---|---|---|---|
| S1 | Adopter | to deploy the hub to Fly with a few commands | I don't need to run a server myself | `fly launch` + `fly deploy` from `server/` gives a working hub URL. A one-time setup link in the deploy log creates my account with mandatory MFA. Public sign-up stays closed | P0 |
| S2 | Owner | to run the hub on my desktop Mac instead (until P3 the hub is Fly-only) | no project data leaves my network | One install script sets up a launchd service plus a Cloudflare Tunnel; the hub is reachable only through the tunnel | P3 |
| S3 | Owner | separate staging and prod hubs | I can test hub changes without breaking my real setup | Two instances; the CLI targets one per profile (`--hub prod` by default) | P0 |
| S4 | Owner | to install the CLI on each machine with one command | setup is the same on the Macs and the GPU server | P0: one checksum-verified `curl … \| sh` works on macOS and Linux arm64. P5: Homebrew tap and signed releases | P0 / P5 |

### Onboarding projects and harnesses

| # | As a… | I want… | So that… | Acceptance | Phase |
|---|---|---|---|---|---|
| O1 | Owner | one command that registers a project with title, goal and status | adding work takes seconds | `cote add --title --goal --status` in a project folder creates the project card | P0 |
| O2 | Owner | the first `cote add` on a new machine or harness to enroll it automatically | I log in once per harness, never again | A short code appears; I approve it on my phone and tick the workspaces this machine and harness may use; hooks and skills are installed. Later `cote add` calls in those workspaces never ask again | P0 |
| O3 | Owner | to onboard from inside a GUI app (Claude desktop, Cowork, Antigravity, Codex app) | I don't have to open a terminal | I type "register this project with the hub"; the skill drafts title, goal and status, I confirm, and it runs `cote add` | P0 (Claude) / P3 (others) |
| O4 | Owner | projects to land in the right workspace automatically | work and personal never mix by accident | Path/remote rules assign them (e.g. work drive → Initech); an unmatched project asks once | P0 |
| O5 | Owner | everything else set in the hub, not on the machine | I manage settings in one place | Project mode (up to the local cap), intervals, env, Slack channel and thresholds are editable in the dashboard. **Local-only by design:** mode cap, `remote_approval`, workspace rules, and permission to loosen guards | P0 (mode applies from P2) |
| O6 | Owner | to remove a machine or harness | a lost laptop can't report or receive | `cote remove`, or Revoke in the dashboard; that node's next call fails | P0 |

### Monitoring

| # | As a… | I want… | So that… | Acceptance | Phase |
|---|---|---|---|---|---|
| M1 | Owner | one board of all sessions grouped by workspace | I see what's happening in 10 seconds | Columns: Needs you · Working · Idle · Stale. Each card shows project, harness, machine, goal, last status and age | P0 |
| M2 | Owner | a status summary about every 30 min while a session works | I know progress without opening it | ≤ 5 lines, sent only if something changed; the interval can be set from 5 to 60 min | P0 |
| M3 | Owner | to see which sessions went quiet or can't receive messages | I don't assume a session is fine when it isn't | Badges: "listening", "turn-end only", "unreachable", "active but not reporting" | P2 |
| M4 | Owner | a focus view for one workspace | I can think about Acme only, for example | The filter persists. Notifications are already separated by per-workspace Slack channels, which I can mute in Slack | P0 |
| M5 | Owner | monitor-only mode by default | nothing can steer my agents until I choose | New nodes start at `monitor`; switching to control is a local setting on that machine | P0 |

### Decisions and control

| # | As a… | I want… | So that… | Acceptance | Phase |
|---|---|---|---|---|---|
| D1 | Owner | to be notified in Slack when a session asks a question | I don't have to watch the dashboard | One Slack thread per session; the question appears with its options as buttons. Taps take effect once control exists (P2) | P1 |
| D2 | Owner | to answer a multiple-choice question with one tap in Slack | small decisions take seconds | The tap is delivered within seconds if the session is idle and listening, otherwise at its next turn end. A question marked `consequential` shows only "Open in dashboard" | P2 |
| D3 | Owner | to send a free-text instruction to a session | I can redirect work from anywhere | The dashboard (MFA session) has a send box; the instruction arrives as one batched continuation; Slack can't send free text (mixed policy) | P2 |
| D4 | Owner | to see permission prompts on my phone when I'm away | I know why a session stalled | By default (`remote_approval: off`) I can see and **deny** remotely; Allow happens at the machine. Optionally `signed` (passkey per action, P4) or `trusted` (at my own risk, with a warning banner) enable remote Allow | P2 |
| D5 | Owner | sessions to check for messages every 5 min while they wait for me | answers are picked up fast | Free on Claude Code and OpenCode. A cheap model-turn wake on Antigravity, backing off to 30 min when nothing is open. Codex picks messages up only at turn end | P2 |
| D6 | Owner | to stop a session from my phone | I can halt runaway work | `stop` jumps the queue and the session wraps up at its next turn; the dashboard shows "stop requested" until it confirms | P2 |
| D7 | Owner | to change intervals by telling the session | I don't have to switch tools | "hub inbox 10m" or "hub status 60m" in the session sets that session's override, which is visible and editable in the dashboard | P2 |

### Safety and separation

| # | As a… | I want… | So that… | Acceptance | Phase |
|---|---|---|---|---|---|
| G1 | Owner | public publishing to be held for my approval | nothing goes public by accident | Agents can't push to public repos or publish at all. Publishing runs in a CI workflow that waits for my approval in GitHub (mobile too); the dashboard shows it as pending with a link. An agent's direct attempt is blocked and turned into a promotion request | P1 |
| G2 | Owner | money-costing compute above a threshold held for approval | I don't get surprise bills | Per-project paid keys have provider spend caps. Known paid-compute commands (e.g. a cloud GPU launch) are held for approval. Local or free long runs are not held | P1 |
| G3 | Owner | agents never to hold the credentials for those actions | even a confused or hijacked agent can't do it | Agents can push only to private repos (public repos are promoted by CI I approve); `cote doctor` shows no other reachable publish credentials; paid keys are capped | P1 |
| D9 | Owner | prompts to show at the machine when I'm there, and reach me when I'm not | I'm not disturbed at my desk | Idle ≥ 10 min, or the Away toggle, means away; at the desk the local dialog appears at once. Either way the prompt is listed in the hub | P2 |
| D8 | Owner | to know when a message may or may not have been acted on | I never get a silent double run | A message whose delivery is uncertain shows as "ambiguous"; I mark it done or re-send it | P2 |
| G6 | Owner | the guard list kept on each machine, and a repo only able to tighten it | a hacked hub or a bad repo can't weaken it | Guard defaults live in the local node config; `.agents/hub.yaml` can add guards but not remove them | P1 |
| G4 | Owner | no agent able to instruct another session | one hijacked session can't spread | Node logins cannot create messages (tested in P0) | P0 |
| G5 | Owner | work memory kept separate from personal memory | I don't leak employer knowledge | Each workspace has its own knowledge repo; nothing is shared across workspaces by default | P4 |

### Operations

| # | As a… | I want… | So that… | Acceptance | Phase |
|---|---|---|---|---|---|
| X1 | Owner | automatic backups and a tested restore | I don't lose project history | Daily backups to S3-compatible storage; a restore rehearsal is part of every upgrade | P0 |
| X2 | Owner | to upgrade PocketBase safely | a pre-1.0 upgrade doesn't break security | Build from the pinned source version, run the authorization-regression suite on staging, then promote | P0 |
| X3 | Owner | to see which credentials agents can reach on a machine | I know what an agent could do | `cote doctor` lists gh/SSH/cloud/API credentials; control can't be enabled while it reports blockers | P1 |
| X4 | Owner | cost and usage per project | I see where money goes | Telemetry view per project and workspace | P4 |
| X5 | Owner | phone notifications without Slack | I'm alerted even if Slack isn't set up | PWA web push for questions and prompts; WhatsApp as an optional notifier | P4 |
| X7 | Owner | to archive finished projects | the board stays focused | Archived projects leave the board; history is kept per the workspace retention setting | P1 |
| X9 | Owner | to see which projects I started, finished and abandoned in a year, and why | I can revive a good one and learn from the rest | The Portfolio page lists them by year and keeps them after old events are removed. Sessions may suggest an outcome with `cote outcome`; only I can set it | Built |
| X8 | Owner | to run headless or local-model sessions under the hub | GPU server jobs are steerable too | `cote run <harness>` wraps the session in a PTY with the same inbox | P4 |
| X6 | Owner | Cowork and local-model sessions to show up too | nothing is invisible | Cowork appears as monitor-only after its spike; OpenCode on the GPU server with local models appears with control marked "best effort" | P3 |

### Memory

| # | As a… | I want… | So that… | Acceptance | Phase |
|---|---|---|---|---|---|
| K1 | Owner | sessions to propose lessons at the end of their work | good experience is reused | ≤ 3 proposals per session, shown in a review queue | P4 |
| K2 | Owner | to accept or reject lessons with one tap | memory stays clean | An accepted lesson is committed to that workspace's knowledge repo | P4 |
| K3 | Session | to read the relevant lessons when starting | I don't repeat known mistakes | The `knowledge` skill loads the project note and matching lessons at session start | P4 |

### Public release

| # | As a… | I want… | So that… | Acceptance | Phase |
|---|---|---|---|---|---|
| P1 | Owner | the public repo to contain nothing about my work or data | I can publish safely | CI runs gitleaks plus a private-terms check against a list stored outside the repo; human diff review before every push | P5 |
| P2 | Adopter | a quickstart, a threat model and adapter docs | I can trust it and extend it | README quickstart, `SECURITY.md` and a per-harness capability table | P5 |
| P3 | Adopter | to add my own harness | it works with my tools | An `adapters/<name>/` folder with hook config plus a capability manifest; a contribution guide | P5 |

## 3. Onboarding walkthrough

### Step 1 — Hub (once)

**Fly.io**
```
git clone <public repo> && cd agentcote/server
fly launch --copy-config --name myhub-prod      # creates the app and a volume
fly deploy
open https://myhub-prod.fly.dev                 # create your account; MFA is mandatory
```
Repeat with `myhub-staging` for the staging hub.

**Local Mac** (P3)
```
./install-local.sh --tunnel cloudflare --hostname hub.example.com
# installs the pinned PocketBase under launchd and starts cloudflared
# dashboard and admin paths are behind Cloudflare Access; node API paths use the node login
```

The deploy log prints a **one-time setup link**. Open it to create your account; MFA is mandatory.
Public sign-up stays closed.

Then, in the dashboard:
1. Create the workspaces (e.g. Globex, Acme, Initech, Personal).
2. Pick a Slack channel for each.
3. Leave defaults alone: monitor mode, a 30-min status interval, and an inbox check every 5 min while a question is open (30 min otherwise; instant where the zero-token listener works).

### Step 2 — CLI on each machine (once per machine)

```
brew install <tap>/hub          # macOS
curl -fsSL <release>/install.sh | sh   # GPU server / Linux arm64
hub login --hub https://myhub-prod.fly.dev   # only stores the URL; no password here
```

Write the workspace rules (one time; they live only on this machine):
```
# ~/.config/agentcote/rules.yaml
- match: "*/Work Drive/*"   → Initech
- match: "github.com/acme/*"               → Acme
- match: "*/Cloud Drive (work)/*"      → Acme
- match: "*"                                   → ask
```

### Step 3 — Each project and harness (the one command)

From a terminal:
```
$ cd ~/dev/demo-video
$ hub add --harness claude-code --title "Demo video pilot" \
          --goal "Validate the model on pilot data" --status "engine comparison"

  First time for claude-code on desktop.
  Approve on your phone:  https://myhub-prod.fly.dev/enroll   code: KX4-92P
  ✓ Approved for workspaces: Acme, Globex, Personal. Hooks + skills installed (mode: monitor).
  ✓ Project "Demo video pilot" → workspace Acme (rule: github.com/acme/*)
```

From inside a GUI app:
> **You:** register this project with the hub
> **Agent (skill):** I'll register it as **"Demo device"**. Goal: "test plan and firmware"; status: "test plan drafted"; workspace: **Acme**. OK?
> **You:** yes
> *(First time on this harness, you also approve the enrollment code on your phone.)*

Later projects on the same machine and harness, in any approved workspace, show no code; they register instantly.

### Step 4 — Choose control where you want it

- In the dashboard you choose the project's mode, but it **can never exceed the machine's local cap**.
- To allow control on a machine, run `cote doctor`, fix any credential blockers it reports, then run `cote mode control` once on that machine. This is deliberately local.
- Remote Allow of permission prompts stays off unless you also run `cote remote-approval signed` (P4), or `trusted --i-accept-risk`.

## 4. Daily use

### Morning glance (dashboard)

```
┌ AgentCote ── [All] Globex  Acme  Initech  Personal ─────────────── 09:12 ┐
│ NEEDS YOU (3)                                                                  │
│  ● Initech   demo-scheduler        Claude · desktop  "Use RRULE or custom?"  12m   │
│  ● Acme demo-video      Codex  · laptop     Permission: git push    4m    │
│  ● Personal Demo novel    Claude · desktop  "Ch.7 tone: A or B?"    1h    │
│ WORKING (4)                                                                    │
│  ◐ Globex  demo-api         Claude · desktop  "Running test-set eval"   8m    │
│  ◐ Personal  demo-chem          OpenCode · gpu-box (local) "Epoch 14/40"         22m   │
│ IDLE (6) · STALE (1: "active but not reporting" — demo-ml)                    │
└────────────────────────────────────────────────────────────────────────────────┘
```

### A question while you're away (Slack)

```
#hub-initech › demo-scheduler (Claude · desktop)
  ❓ Recurring slots: use RRULE (iCal standard) or a custom weekly table?
     [ RRULE ]  [ Custom table ]  [ Open in dashboard ]
  → you tap RRULE → "✓ delivered (listening)" → session continues
```

### Instruction or approval that can run something

Free-text instructions are never sent from Slack. "Open in dashboard" takes you to the session,
where you're already logged in with MFA. Permission prompts by default:

```
demo-video (Codex · laptop) — Permission request (waiting at the machine)
  git push origin feature/armpair        (private repo)
  [ Deny ]   Allow: at the machine     ← remote_approval: off (default)
```

With `remote_approval: signed`, an **Allow** button appears and asks for Face ID. With `trusted`,
it appears without that, and a red banner says this node accepts hub-approved commands.

### A guarded action

```
demo-api tried to: publish dataset to Zenodo           ⚠ public publishing (blocked)
  The agent has no Zenodo credentials. A promotion request was opened:
  CI workflow "publish-dataset" is waiting for your approval in GitHub.
  [ Open in GitHub ]
```

### Small things

| You want to… | Do this |
|---|---|
| Wait less for answers in one session | Say "hub inbox 5m" in it, or set it on the project card |
| Get fewer updates | "hub status 60m" |
| Silence other workspaces | Use the focus filter |
| Stop a runaway session | **Stop** on the card; the session wraps up at its next turn |
| Run a local-model job on the GPU server | Use OpenCode with its plugin (zero-token wake), or `cote run <harness>` (P4) |
| Retire a project | Archive it on the card (sessions stop showing; history is kept) |
| Lose a laptop | Revoke its nodes in the dashboard |

## 5. What you never do

- Log in to Anthropic, OpenAI or Google for the hub.
- Paste API keys into the hub.
- Re-enroll after the first time on a machine and harness.
- Open inbound ports on your machines.
