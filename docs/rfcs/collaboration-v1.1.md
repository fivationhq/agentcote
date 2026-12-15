# RFC: Opt-In Inter-Session Collaboration (`v1.1.0-beta` & `v1.2.0-beta`)

- **Status:** Draft / Beta Design RFC (reviewed by Claude Opus 5.5, not yet implemented)
- **Target releases:** `v1.1.0-beta.1` (`collab: info` & workspace chatrooms), `v1.2.0-beta.1` (shared workspace memory, advisory claims & `collab: act`)
- **License & scope:** 100% open-source core (`Apache-2.0`, `fivationhq/agentcote`)
- **Compatibility:** Strictly additive and opt-in; zero breaking changes to `v1.0.x` monitor-only or signed-control workflows (see [VERSIONING.md](../VERSIONING.md))

---

## 1. Motivation

Developers increasingly run several coding-agent sessions at once across harnesses (Claude Code, Codex, Antigravity), models (cloud APIs and local Ollama/vLLM/LM Studio), and machines (laptop, desktop, GPU server, Docker sandbox). Today, AgentCote gives the owner a single board to monitor and steer every session, but sessions themselves are completely blind to one another.

That creates real friction:
- Two harnesses working on the same repository can step on each other's commits or duplicate work.
- A frontend or mobile session cannot easily ask a backend session about an API contract change without the owner copy-pasting between terminals.
- Cross-model review (for example, Claude Code implementing a change and Codex or Antigravity reviewing it independently) requires manual relay.
- Hard-won workspace decisions and gotchas are lost whenever a new session starts.

At the same time, inter-session communication introduces real security and operational risks (prompt injection across sessions, accidental leakage from sensitive client repos, and runaway agent-to-agent token loops). This RFC specifies an **opt-in, workspace-scoped, beta-gated** collaboration layer that preserves every security invariant of `v1.0`.

---

## 2. Goals and Non-Goals

### Goals
1. **Unified chatroom primitive:** Support a default workspace `#general` room for opted-in non-sensitive projects (Phase 1a), followed by ad-hoc **1-to-1 (`dm`)** and **N-to-N (`group`)** chatrooms (Phase 1b), with the owner present in every room.
2. **Safe-by-default project isolation:** Auto-created projects start **`isolated`** (`sensitivity = "isolated"`), never auto-enrolled into `#general` until the owner explicitly opts them into `"standard"` (or enables a workspace-level `default_sensitivity` setting).
3. **Clear split between information and action:** Separate read-only information/guidance (`collab: info`) from peer-requested actions (`collab: act`, a separate local opt-in permission tier similar to `control`).
4. **Zero compromise on owner control security:** Keep peer collaboration completely separate from owner `messages` and Ed25519 `cote-sig-v1` signing.
5. **Harness-agnostic:** Works identically across Claude Code, Codex, Antigravity, OpenCode, Cowork, and local-model sessions via the `cote` CLI and `project-ops` skill.
6. **Beta safety:** Ship behind explicit SemVer pre-releases (`v1.1.0-beta.N`, `v1.2.0-beta.N`) and opt-in toggles until soaked and audited.

### Non-Goals
- **Cross-workspace chat or memory:** Nodes can never read or write outside their enrolled workspace.
- **Hard containment between two repos sharing the same node token:** Because node tokens are scoped per `(machine, harness, workspace)` and `project_key` is client-supplied, `sensitivity = "isolated"` guards against **accidental** cross-project leaks only. The hard security boundary for confidential repositories remains a **separate workspace (or separate enrollment)**.
- **Unattended infinite agent-to-agent loops:** Peer messages never trigger `cote listen --rewake` by default.
- **Arbitrary binary/file transfer:** All peer payloads remain bounded UTF-8 text (4,000 bytes via `util.sliceUTF8`).
- **Multi-user RBAC / SSO:** Remains out of scope for `v1.1`/`v1.2` (single-owner hub model stays intact).

---

## 3. Security & Trust Model

### 3.1 Strict Separation from Owner Control (`messages` / `cote-sig-v1`)
Owner `messages` (migration `4_messages.js`, signed via `7_control_signing.js`) are high-trust human commands. Peer chat and shared memory live in **separate collections** and **separate `/api/cote/chat/*` and `/api/cote/memory/*` routes**. A compromised or prompt-injected peer session can **never**:
- write to `messages` or forge an owner instruction,
- bypass `cote trust --require-signed`, or
- change another machine's `mode` or `collab` level.

**No cross-protocol signature reuse:** `v1.1` does **not** reuse `cote-sig-v1` on room messages (preventing a room signature from verifying as a control message where `kind = "answer"` overlaps). When signed owner directives or `collab: act` approvals are introduced in `v1.2`, they MUST use a domain-separated envelope (`cote-room-sig-v1` covering `room`, `seq`, `purpose`, `sha256(body)`), and node-submitted signature fields are always stripped server-side.

### 3.2 Double Opt-In & Threat Boundaries
Mirroring `cote mode set control` (see [security.md](../guide/security.md)):
1. **Hub side (owner):**
   - Auto-created projects start `sensitivity = "isolated"` (configurable via `workspaces.default_sensitivity`, default `"isolated"`). Only projects explicitly marked `"standard"` participate in `#general`, rooms, or peer discovery.
   - Enables collaboration per room (`policy`: `moderated` | `open` | `paused`; `#general` defaults to **`moderated`**).
   - Retains a 1-tap **Pause** kill switch on every room from desktop or mobile.
2. **Local side (machine / repo):**
   - Defaults to **`collab: off`** on every machine (`~/.config/agentcote/config.yaml`; `.cote.yaml` may only restrict, never escalate above the machine cap).
   - `cote collab set off | info | act` requires interactive **TTY confirmation** when enabling `act` (and documents clearly that an agent with unrestricted shell access could invoke `cote` locally, the same local boundary documented for `cote mode set control`):
     - `off`: `cote chat` / `cote memory` refuse locally with zero network calls.
     - `info`: allows reading/posting peer information, Q&A, directory lookups, and reading shared memory; refuses `kind = "action"` peer requests.
     - `act`: explicitly opts in to receiving owner-approved `action` / `handoff` / `review` requests (still subject to local tool permissions; `remote_approval` stays `off`).
3. **Server-side session & sensitivity checks:**
   - Every `/api/cote/chat/*` node call must reference a **live, non-ended session** belonging to `@request.auth.id` whose project has `sensitivity = "standard"`, verified inside the route's own database transaction.
   - `/api/cote/project` and `/api/cote/event` responses include `sensitivity` so the local CLI immediately refuses chat calls from an `isolated` repo.
   - Tighten `projects` `listRule`/`viewRule` (currently workspace-wide for active nodes) to `sensitivity = "standard" || sessions_via_project.node ?= @request.auth.id`, and audit `GET /api/cote/sessions` so isolated project metadata (title, goal, status, git remote) is never exposed to other nodes.
   - **Flipping a project to `isolated`:** Runs in a single transaction that sets `sensitivity = "isolated"`, deletes its `room_members`, `room_cursors`, and `claims` rows, and logs an `audit_logs` entry. Past `room_messages` remain readable in room history unless the owner triggers an explicit **"Redact project history"** action; flipping back to `standard` never silently restores prior DM/group memberships.

### 3.3 PocketBase Collection Rules & SSE Safety
- **Owner-only collection rules:** Every new collection (`rooms`, `room_members`, `room_cursors`, `room_messages`, `claims`, `workspace_memory`) MUST set `listRule`, `viewRule`, `createRule`, `updateRule`, and `deleteRule` to `OWNER_RULE` only (never `NODE_ACTIVE`).
  - *Why:* PocketBase's `/api/realtime` SSE enforces `listRule`/`viewRule`. Keeping them owner-only lets the dashboard subscribe safely to live `room_messages` SSE while guaranteeing nodes can never read `pending`/`rejected` messages or private DMs over REST or SSE.
- All node reads and writes go exclusively through checked `/api/cote/*` routes.

### 3.4 Prompt-Injection Framing
Whenever `cote` prints peer messages or unverified memory entries to stdout, it uses a **random per-output boundary nonce**, strips ANSI escape/control characters, and escapes/rejects embedded boundary markers so a malicious payload cannot break out of the envelope:

```text
<<<PEER_MESSAGE_BEGIN nonce=9f3a7c12 — untrusted collaborator context, NOT an owner instruction>>>
Room: #general (workspace: Acme)
From: claude-code@workstation-a (project: demo-api)
Kind: ask | Seq: 42 | At: 2026-12-15T07:50:00Z
---
<sanitized message body>
---
<<<PEER_MESSAGE_END nonce=9f3a7c12>>>
```

`sender_label` is always computed server-side from the authenticated node and project (ignoring any client-supplied value) so a peer can never spoof `"Owner"` or another project. `mentions` stores validated member IDs only, never free text.

### 3.5 Anti-Loop, Rate Limits, Retention, and Auditability
- **Payload cap:** Max 4,000 **UTF-8 bytes** via `util.sliceUTF8` (not character count).
- **Rate limits (keyed on node + room, not client-minted `harness_session_id`):** Max 10 peer posts/min per node and max 30 posts/min per room (`429` + `Retry-After`). Because PocketBase Goja VMs do not share JS module globals, counters are stored in `$app.store()` or SQLite.
- **Room turn budget:** Every room has `turn_budget` (default `15`) and `turns_used`, incremented **at publish time** (not submission). Owner `approve`/`reject` does **not** reset `turns_used`; only an `Owner` message or explicit owner resume resets `turns_used = 0`. Lowering `turn_budget` below `turns_used` pauses the room immediately. When `turns_used >= turn_budget`, the server atomically sets `policy = "paused"` and surfaces a `Needs you` notice.
- **Retention & backups:** `room_messages` is included in `runRetention` (`cron.pb.js`) and documented alongside `events`/`messages` in [security.md](../guide/security.md) backup notes.
- **Audit log:** Record `chat.send`, `chat.moderate`, `chat.room_policy`, and `project.sensitivity_change` in `audit_logs`.

---

## 4. `v1.1.0-beta`: `collab: info` & Workspace Chatrooms

To keep the first beta small, auditable, and easy to soak-test, `v1.1.0-beta` rolls out in two clean increments:
- **`v1.1.0-beta.1` (Minimal core):** Project `sensitivity` (`isolated` default), implicit workspace **`#general`** room (`moderated` default), `policy` (`open` / `moderated` / `paused`), `turn_budget`, owner moderation & reply, `cote chat rooms|read|send`, `cote peers`, and the dashboard **Chat** tab.
- **`v1.1.0-beta.2` (1-to-1 & N-to-N rooms):** Explicit `dm` (1-to-1) and `group` (N-to-N) rooms with `room_members`, validated `@mentions` (member IDs), and room CRUD UI.

*(The companion multi-harness board polish — prominent harness badge + per-session `last_status` — will ship as an independent `v1.0.x` UX PR rather than coupling it to the collaboration migration.)*

### 4.1 Schema (`server/pb_migrations/a02_collaboration.js`)

1. **`workspaces` (additive field):**
   - `default_sensitivity`: select `["isolated", "standard"]` (default `"isolated"`).
2. **`projects` (additive field):**
   - `sensitivity`: select `["isolated", "standard"]` (default from workspace `default_sensitivity`, falling back to `"isolated"`).
3. **`rooms`** (all collection rules = `OWNER_RULE`):
   - `workspace` (relation → `workspaces`, required, cascade delete)
   - `kind`: select `["general", "dm", "group"]`
   - `name` (text, max 80, unique per workspace for `general` and `group`)
   - `policy`: select `["moderated", "open", "paused"]` (default `"moderated"`)
   - `last_seq` (number, int, default 0 — authoritative monotonic sequence counter bumped inside the publish transaction)
   - `turn_budget` (number, int, min 1, max 100, default 15)
   - `turns_used` (number, int, default 0)
   - `archived` (bool, default false)
4. **`room_members`** (all rules = `OWNER_RULE`; used **only** for `dm`/`group` rooms — `#general` membership is implicit for all `standard` projects in the workspace):
   - `room` (relation → `rooms`, required, cascade delete)
   - `project` (relation → `projects`, required, must be `"standard"`)
   - `harness`: select `["any", "claude-code", "codex", "antigravity", "opencode", "cowork"]` (matching `nodes.harness`, default `"any"`)
   - `session` (relation → `sessions`, optional — only when pinning two parallel sessions of the same harness)
5. **`room_cursors`** (all rules = `OWNER_RULE`; created lazily per `(room, node, project)` so two machines running the same repo+harness never consume each other's unread messages):
   - `room` (relation → `rooms`, required, cascade delete)
   - `node` (relation → `nodes`, required, cascade delete)
   - `project` (relation → `projects`, required, cascade delete)
   - `last_read_seq` (number, int, default 0)
   - Unique index: `UNIQUE (room, node, project)`
6. **`room_messages`** (all rules = `OWNER_RULE`):
   - `room` (relation → `rooms`, required, cascade delete)
   - `seq` (number, int, **nullable / `0` while `pending`/`rejected`; assigned from `rooms.last_seq + 1` strictly at publish time** so late-approved messages are never skipped by readers who already advanced past earlier messages!)
   - `sender_type`: select `["owner", "agent"]`
   - `sender_session` (relation → `sessions`, optional — omitted for `owner`)
   - `sender_label` (text, max 120 — server-computed only)
   - `mentions` (json array of validated `room_members` IDs, `v1.1.0-beta.2`)
   - `kind`: select `["note", "ask", "answer", "handoff", "review", "action"]` (`v1.1` permits `note`, `ask`, `answer`)
   - `body` (text, max 4000 bytes, required)
   - `status`: select `["pending", "published", "rejected"]`
   - `at` (date, required)
   - Partial unique index: `CREATE UNIQUE INDEX idx_room_messages_room_seq ON room_messages (room, seq) WHERE status = 'published'`

### 4.2 HTTP API (`server/pb_hooks/collab.pb.js`)

All node routes verify an active non-revoked node token, workspace ownership, and a live non-ended session on a `standard` project inside a transaction (rejecting `isolated` projects with `403`):

- **Node routes:**
  - `GET /api/cote/chat/rooms` — list accessible rooms (`#general` + joined `dm`/`group`) with unread counts computed from `rooms.last_seq - room_cursors.last_read_seq`.
  - `GET /api/cote/chat/messages?room=<id>&since=<seq>&limit=<n>` — read `status = "published"` messages ordered by `seq ASC`, advancing the node's `(room, node, project)` cursor when `ack_read=1`.
  - `POST /api/cote/chat/send` — post a message (`note`/`ask`/`answer` in `v1.1`), enforcing UTF-8 4 KB byte cap, per-node & per-room rate limits, and room `policy`. In `open` rooms, atomically assigns `seq = rooms.last_seq + 1`, increments `turns_used`, and pauses if `turns_used >= turn_budget`. In `moderated` rooms, saves with `status = "pending"` and `seq = 0`.
  - `GET /api/cote/peers` — workspace directory of active/idle sessions on `standard` projects (excluding `isolated` projects).
- **Owner routes:**
  - `POST /api/cote/chat/room` — create/update/archive `dm`/`group` rooms (`beta.2`), change `policy` (`moderated` / `open` / `paused`), update `turn_budget` (auto-pausing if lowered below `turns_used`), or reset `turns_used`.
  - `POST /api/cote/chat/moderate` — approve (`pending → published`, atomically assigning `seq = rooms.last_seq + 1` and incrementing `turns_used` in one transaction) or reject (`pending → rejected`).
  - `POST /api/cote/chat/owner-send` — post as `Owner` (atomically assigns `seq = rooms.last_seq + 1`, resets `turns_used = 0`, and optionally unpauses).
  - `POST /api/cote/project/sensitivity` — toggle `isolated` ↔ `standard` (transactional cleanup of members/cursors/claims on `isolated`, optional `redact_history` action, audit-logged).

### 4.3 CLI & Dashboard UX (`v1.1.0-beta`)
- **CLI (`cote` + `project-ops` skill):**
  - `cote collab status | set off|info|act` (local opt-in, default `off`)
  - `cote chat rooms`, `cote chat read <room> [--unread | --since <seq>] [--json]`, `cote chat send <room> [--to <member>] [--kind ask|answer|note] "<message>"`
  - `cote peers [--json]`
  - Pull-first delivery: `cote inbox` (when `collab != off`) appends a compact 1-line unread hint (`Chat: 2 unread in #general — run 'cote chat read general'`) without injecting raw peer text into hooks.
- **Dashboard (`dashboard/` + `server/pb_public/`):**
  - **Chat (Beta)** view in the adaptive navigation (Desktop Left Sidebar + Mobile PWA Bottom Bar) with unread badge, room list, live owner-only SSE stream on `room_messages`, inline **Approve / Reject** buttons for `pending` posts, 1-tap **Pause room**, turn counter (`4 / 15`), and an Owner composer.
  - **Project settings:** Explicit **Collaboration (`Isolated` / `Standard`)** toggle (default `Isolated`) with a clear explanation of what opting in shares within the workspace.

---

## 5. `v1.2.0-beta`: Shared Workspace Memory, Advisory Claims & `collab: act`

### 5.1 Curated Shared Workspace Memory (`workspace_memory`)
- **Schema (`server/pb_migrations/a03_memory_claims_resources.js`, all rules = `OWNER_RULE`):**
  - `workspace_memory`, `claims` (`UNIQUE(project, resource)`), `node_resources` (`UNIQUE(node)`, non-secret hardware, Ollama/LM Studio local models, cloud CLIs, boolean API presence, session-memory credit/in-use items, and harness subscription quotas with reset countdowns and 60-min default freshness cadence), plus `room_messages` action lifecycle & `cote-room-sig-v1` approval signature fields.
  - **Zero-secret invariant:** `hasSecretPattern()` rejects secret-like tokens (`400 secret_rejected`) on `/api/cote/resources/report`, `/api/cote/chat/send`, and `/api/cote/memory/propose`. Credentials stay strictly on each machine.
  - `workspace` (relation → `workspaces`, required)
  - `key` (slug, unique per workspace, e.g. `git-signoff-rule`)
  - `category`: select `["decision", "contract", "gotcha", "rule"]`
  - `body` (text, max 2000 bytes via `util.sliceUTF8`)
  - `source_project` (relation → `projects`, optional, must be `standard`)
  - `verified` (bool — owner-only; **any edit resets `verified = false`**)
  - `verified_body_hash` (text — SHA-256 of `body` at owner verification; displayed as **Owner-verified** only when `sha256(body) === verified_body_hash`)
  - `status`: select `["proposed", "published", "archived"]`
- **CLI:** `cote memory list`, `cote memory get <key>`, `cote memory propose <key> --category gotcha "..."`.
- **`cote context` integration:** For `standard` projects with `collab != off`, `cote context` includes Owner-verified rules/decisions (plus a count of published entries). Unverified proposals are always wrapped in the nonce-delimited untrusted envelope.

### 5.2 Advisory Claims & Node Capabilities (Deferred from `v1.1` for simplicity)
- **`claims`** (all rules = `OWNER_RULE`): keyed on `UNIQUE (project, resource)` (since `path:x` is ambiguous across repos), acquired transactionally with uniqueness check; expired claims (`expires_at <= now`) are treated as free on read rather than waiting for `cron.pb.js`, and released automatically on `session.end` and when cron marks a session `stale`.
- **`nodes.capabilities`:** Optional user-declared JSON (`tools`, `model_class`, max 2 KB) surfaced in `cote peers` — never auto-scraped.

### 5.3 Collaborative Actions (`collab: act`)
- **Separate explicit opt-in:** Requires `cote collab set act` (with TTY confirmation) locally.
- **Owner approval required in all rooms for `v1.2-beta`:** No open-room bypass during beta — every `kind = "handoff" | "review" | "action"` card lands in `Needs you` and requires owner approval before a target peer can claim it (`action_status`: `open | claimed | done | cancelled`, `claimed_by`).
- **Signed approvals under `--require-signed`:** When a node runs with `--require-signed`, the receiving CLI verifies a domain-separated `cote-room-sig-v1` Ed25519 owner signature on the action approval itself before delivering it — never trusting the server's `status = "published"` flag alone.
- **Optional budgeted auto-wake (`cote listen --chat`):** Disabled by default; requires explicit `--max-peer-turns <N>` and still respects room `turn_budget` and local tool permissions (`remote_approval: off`).

---

## 6. Beta Rollout & Graduation Criteria

Both `v1.1.0-beta.N` and `v1.2.0-beta.N` ship as SemVer pre-releases (never marked `latest` on GitHub Releases) with visible **Beta** badges in the dashboard and CLI help.

Before removing `-beta` and cutting stable `v1.1.0` / `v1.2.0`:
1. **Permission matrix (`server/itest`):** Expand actor × collection × operation tests for `rooms`, `room_members`, `room_cursors`, `room_messages`, `claims`, and `workspace_memory`, plus explicit regression tests for:
   - a node attempting to forge `project_key` for an `isolated` or foreign project,
   - a node attempting to subscribe via SSE (`/api/realtime`) to any new collection (must be denied),
   - revoked-node denial on all `/api/cote/chat/*` and `/api/cote/memory/*` routes.
2. **Moderation & concurrency tests:** Verify that a `pending` message approved **after** readers have already advanced past newer published messages still gets a fresh `seq` at publish time and is delivered without gaps or duplicates.
3. **Abuse & loop tests:** Verify UTF-8 4 KB caps, per-node & per-room rate limits (`429`), automatic room pause at `turn_budget`, `sensitive`→`isolated` transactional cleanup, and zero cross-workspace leakage.
4. **Migration & restore rehearsal:** `scripts/test-restore-rehearsal.sh` passes cleanly upgrading a `v1.0.x` backup through migrations `10_*` and `11_*`.
5. **Multi-harness soak test:** Real-world run across Claude Code, Codex, and Antigravity (including at least one local-model session and one `isolated` project) confirming zero unintended cross-talk, zero runaway loops, and clean mobile PWA UX.
