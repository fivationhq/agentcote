# Resource Hub, Task Routing and Collaboration UX (beta) — revision 2

Status: design, revised after the Codex adversarial review, awaiting owner approval · Date: 2026-12-16
Branch: `beta/v1.1-collaboration` · Builds on: [RFC collaboration-v1.1](../../rfcs/collaboration-v1.1.md)
Examples use the repository fixtures only (workspaces `Acme`, `Globex`, `Initech`, `Personal`;
projects `demo-*`; hub `cote.example.com`; machines `workstation-a`, `workstation-b`).

## 1. Intent

The owner runs many agent sessions (Claude Code, Antigravity, Codex) across several machines and
workspaces. They want one place to:

1. See every resource **once**: hardware, local models, cloud CLIs, API presence, plans and credits,
   with limits, credits and reset times.
2. See which sessions can reach each resource.
3. Let a session send a task to another session that can do it with that resource, under the owner's
   approval policy.
4. Turn collaboration on easily, with every trust switch visible in one place.
5. Decide when workspaces may talk to or use each other. They are sealed by default.

The live check on 16 Dec showed that the server side of chat works. Agents are never told that a message
or task is waiting, and the opt-in path is hard to find.

## 2. Principles (from the review)

- **Machines decide, the hub records.** Each machine holds its own limits ("ceilings"). The hub can narrow
  what happens inside them but never widen them. The machine reports every accept and reject to the hub.
- **A rejection can be resolved at the machine.** A blocked task waits. At that machine the owner chooses
  *allow once*, *allow always* (which raises the local limit for that resource) or *keep rejected*.
- **Every action is signed and bound to its target.** A signature covers the task ID, resource, sender,
  receiving scope, target and body hash. Nothing is approved in blanket form.
- **Display deduplication is not authorisation.** Grouping rows by hostname or account is only for
  display. Access needs evidence from the node itself.
- **Scope is stored and re-checked at every step**: approval, read, claim, completion and result delivery.
- **Peer text never looks like an owner instruction.** That includes on older CLIs.

## 3. Goals, non-goals, anti-goals

**Goals:** a deduplicated inventory with filters; fresh limits, reported automatically and editable, each
showing its source and age; task routing with Auto and Manual approval, the machine having the final say;
notices to agents; a Security page; workspace links chosen by the owner.

**Non-goals:**
- No automatic scheduling across resources.
- No secrets stored or relayed.
- No metering of real usage per task.
- No change to the meaning of owner control messages.

**Anti-goals:**
- Hub-only escalation of any trust setting.
- A resource becoming Auto without the machine allowing it.
- Access across workspaces that the owner did not create.
- The page growing with the number of sessions.

## 4. Approach

First-class resource records (option B, chosen by the owner on 16 Dec), rather than merging per-node
reports at read time. Commit `c242267` (one card per machine) remains as an interim fix until stage 1
replaces the read path.

## 5. Resource model

### 5.1 Identity and access

| Kind | Display key | Access evidence |
|---|---|---|
| hardware, local_model, cloud_cli, api | `machine:<installation_id>/…` | **Only nodes that reported the item themselves** (a PATH or environment probe runs per process, so nodes on one machine can differ) |
| plan, credit | `account:<provider>:<fingerprint>` | The node reported the same fingerprint, and the fingerprint was computed locally from a verified account id |

- `installation_id` is a random ID that the CLI stores in its config on first run and sends with every
  request. Hostname is used only as a display label. Two installations that share a hostname are not merged.
- An account with no verifiable id gets no fingerprint. It stays a separate row per node until the
  owner merges the rows. A merge only affects the display and never grants access.
- `resource_access` (resource, node, `last_reported`) is written only from that node's own reports. When
  a claim is made, the access row must be fresh: reported within `2 × refresh_interval`.

### 5.2 Collections (migration `a04_resource_hub.js`, all rules `OWNER_RULE`; nodes go through `/api/cote/*` only)

**`resources`**
- `key` (unique)
- `kind`
- `scope`
- `installation` (text)
- `label`
- `details` (json, secret-checked)
- `limit_text`
- `remaining_pct` (number) with `remaining_known` (bool). PocketBase numbers default to 0, so the
  flag separates "unknown" from "exhausted".
- `credits`
- `reset_at`
- `status`
- `value_source` (`reported | owner`), `value_updated_at`, `value_updated_by`
- `refresh_interval_min` (default 60)
- `hub_approval` (`inherit | auto | manual`, default `inherit`)
- `merged_into`
- `first_seen`, `last_seen`, `archived`

**`resource_access`**
- Fields: `resource`, `node`, `last_reported`
- Unique on (resource, node)

**`resource_tasks`**
- Who and what: `workspace` (the sender's), `resource`, `from_session`, `from_label` (computed by the
  server), `to_session` (optional), `body` (at most 4,000 UTF-8 bytes, secret-checked)
- Scope: `scope_workspaces` (json, fixed when the task is created), `scope_link` (relation, optional)
- Lifecycle:
  - `status`, one of: `pending_hub_approval`, `open`, `blocked_by_machine`, `claimed`, `uncertain`,
    `done`, `failed`, `cancelled`, `rejected`, `expired`
  - `claimed_by_session`, `claim_generation` (int), `lease_expires_at`
  - `result` (at most 4,000 bytes, secret-checked), `failure` (secret-checked)
  - `idempotency_key` (unique per sender)
  - `machine_decision` (json: `{installation, decision: accepted|rejected|allowed_once|allowed_always, reason, at}`)
- Signature fields for the task approval envelope (§6.4)
- `created`, `updated`

**`machine_policy`**
- What each machine reports about its own limits; read-only on the hub.
- `installation` (unique), `collab_ceiling` (`off|info|act`), `remote_collab_change` (`never|confirm|direct`),
  `auto_allowed` (json list of resource keys or kinds), `require_signed` (bool), `reported_at`

**`hub_policy`**
- A single record.
- `default_mode` (`manual|auto`, default `manual`)
- `paused` (bool)

**`workspace_links`**
- `a`, `b`, `chat` (bool), `resources` (bool), `created_by: owner`, `note`

**`room_members`** is changed: the session-specific membership is made explicit, as a
`member_kind` field (`project | session`). Session members cascade-delete with their session.
`canAccessRoom` treats an empty session as "any session" only when `member_kind = project`.

**`sessions`** gains:
- `effective_mode` (`monitor|control`), resolved per repository by the CLI and sent with each event
- `collab_level` (`off|info|act`), the effective level for that repository
- `installation`

Eligibility uses these session values, never the node's last-seen mode.

### 5.3 Freshness

- Reports upsert resources. A key that a node stops reporting is marked unseen, not deleted.
- **Quota probes run outside the hook path.** The Stop hook spawns a detached probe, rate-limited to
  once per `refresh_interval_min`, which reports on its own. Hook latency is unchanged.
- An owner edit wins until a newer report arrives. Each value shows its source and age, and is marked
  stale after the interval.

## 6. Task routing

### 6.1 Flow

```
send (idempotency key) ──► hub: secret check, rate limit, fix scope_workspaces/scope_link
   hub policy: paused or manual ──► pending_hub_approval ──► owner signs (6.4) ──► open
               auto             ──► open (hub signature not required; machine decides, 6.2)
open ──► notices to eligible sessions (fresh access, effective_mode=control, collab_level=act, in scope)
claim ──► receiving CLI checks LOCALLY: machine ceiling, auto_allowed or valid owner signature,
          effective mode and act for this repo, signature binds this task/resource/target
     ├─ allowed   ──► hub records machine_decision=accepted, status claimed, lease starts
     └─ not allowed ► hub records machine_decision=rejected(reason), status blocked_by_machine
                      owner resolves AT THE MACHINE: allow once | allow always (raises local limit) | keep rejected
claimed ──► lease renewed while working ──► done/failed (conditional on claim_generation)
lease lost (crash/offline) ──► uncertain (never auto re-run) ──► owner: retry | mark done | cancel
```

- Every transition re-checks `scope_workspaces`, the link, isolation, revocation and access inside one
  transaction. If something changed, the task becomes `cancelled` with the reason recorded.
- Unlinking, isolation or revocation cancels every affected non-final task: `pending_hub_approval`,
  `open`, `blocked_by_machine` and `claimed`. A claimed task's result is then withheld from the sender.
- Results and failures are shown to the sender inside the untrusted envelope (RFC §3.4).

### 6.2 Who decides

| Layer | Decides | Can widen? |
|---|---|---|
| Machine (`machine_policy`, local config) | Collaboration ceiling, which resources accept Auto, signature requirement, remote-change mode | Only at the machine |
| Hub (`hub_policy`, `hub_approval`) | Default Auto or Manual, per-resource exceptions, pause, links | Only within machine limits |
| Effective | Hub says Auto **and** the machine allows Auto for that resource | — |

When the hub says Auto but the machine does not allow it, the task is `blocked_by_machine` and shows,
for example: "workstation-a accepts only signed tasks for this resource. Approve here, or allow it on
workstation-a."

### 6.3 Resolving at the machine

- `cote security` in a terminal lists the blocked tasks and pending requests. For each it offers
  *allow once*, *allow always* (which raises the local limit) or *keep rejected*.
- Any `cote` command run in a terminal prints a one-line reminder when items are waiting.
- Every choice is reported to the hub as a `machine_decision` and shown on the task and on the Security page.

### 6.3a Local rules per session and resource

- **Rules live on the machine.** Each one sets a value for a (session or repository) × resource pair:

  | Value | Meaning |
  |---|---|
  | `auto` (default) | Follow the machine limit and the hub policy |
  | `allow_once` | Accept the next matching task, then revert to `auto` |
  | `allow_always` | Always accept matching tasks |
  | `always_reject` | Never accept matching tasks; each rejection is reported to the hub |

- **Precedence**, most specific first: session × resource, then repository × resource, then machine limit,
  then hub policy. `always_reject` at any level wins over hub Auto. `allow_*` can never exceed the
  machine's `collab_ceiling`.
- **Who may change them** (owner decision A, 16 Dec):
  - An agent, through the project-ops skill (`cote security rule set …`), may only **tighten**: set
    `always_reject`, or return a rule to `auto`.
  - **Loosening** (`allow_once`, `allow_always`) needs the owner directly. That means a keypress in an
    interactive terminal (`cote security`), or a signed `cote-config-sig-v1` request from the dashboard,
    applied under the machine's `remote_collab_change` mode.
  - A non-TTY attempt to loosen is refused and reported to the hub.
- Rules are reported to the hub (`machine_policy.rules`, read-only there) and shown on the Security page
  and on resource rows ("this session: always reject").
- Session rules expire when the session ends. Repository rules persist.

### 6.4 Signatures

- A new domain, `cote-task-sig-v1`, with canonical bytes:
  `task:<id>`, `resource:<key>`, `from_session:<id>`, `to:<session id or "any">`,
  `scope:<sorted workspace ids>`, `body_sha256`, `purpose:task-approve`, `nonce`, `at`, `expires`.
- Shared Go and JavaScript test vectors cover target substitution, scope substitution and replay.
- A machine that requires signatures accepts unsigned Auto tasks only for resources in its own `auto_allowed`.
- **The existing approval bug is fixed first.** `app.js` calls the async `loadLocalSigningKey()`
  without `await`, so approvals go out unsigned. The fix awaits the key, and approval fails visibly when
  a required signature cannot be made. An end-to-end test from the dashboard to Go verification is added.

## 7. Delivery to agents

- `GET /api/cote/notices` returns only counts and IDs.
- The hook composes **one** JSON output per harness, combining the status reminder and any notices,
  before writing to stdout.
  - It uses a single deadline for the whole run (existing contract: under 3 seconds).
  - Notices are fetched only when the repository's effective collaboration level is at least `info`.
  - Monitor-only machines see no change in behaviour or network calls.
- Notices name the command that clears them. `cote chat read --unread` with no room argument reads the
  unread rooms from the notice, not just `#general`.
- **Waking idle sessions** is off by default. When on, the CLI stores the notice IDs it has already
  acted on and a turn budget in local state, so a new listener per Stop hook cannot wake twice for the
  same notice. Resetting the budget is an owner action.
- Codex has no hooks, so it receives tasks by polling `cote task list` (owner decision). The readiness
  checklist shows this.

## 8. Remote collaboration-level change

- It uses its own endpoint and queue (`/api/cote/config/pending`), never the `messages` channel. Older
  CLIs therefore never receive it, and cannot render it as an owner instruction.
- The CLI states its capability with an `X-Cote-Caps: config-v1` header. The hub queues changes only for
  installations that send it.
- The change is signed with `cote-config-sig-v1`, bound to `installation`, scope, target level, nonce and
  expiry. The pinned owner key is always required for this operation, whatever the `require_signed` setting.
- The machine applies a change only up to its `collab_ceiling`, and only in its `remote_collab_change`
  mode. Raising the ceiling itself is always a local action.

| Mode (set at the machine) | Behaviour |
|---|---|
| `never` | Remote requests are refused and the refusal is reported |
| `confirm` (default) | Queued until the owner confirms in a terminal on that machine (owner decision: B is the default) |
| `direct` | Applied automatically up to the ceiling (owner decision: A is supported, as an opt-in) |

- The level becomes per workspace (`collab` per profile **and** workspace), so a change for a Globex
  session cannot enable `act` for Acme.

## 9. GUI

### 9.1 Resources (`#/resources`)

```
Resources                                    Hub default: Manual ▾   [Pause all auto]
[Type ▾] [Machine ▾] [Workspace ▾] [Harness ▾] [Status ▾] [search…]        ☐ gone
────────────────────────────────────────────────────────────────────────────────
▸ Plans & credits
  Claude plan      62% left · resets 18:00 · reported 12m ago    3 sessions   Manual ▾
▸ workstation-a  (Acme, Personal · claude-code, codex)
  Hardware         10 CPU · 32 GB                                5 sessions
  demo-model       ollama · idle                                 2 sessions   Auto ▾ ✓ machine allows  [Send task]
  other-model      ollama · idle                                 2 sessions   Auto ▾ ✗ machine: signed only
```

- Each approval chip shows the hub setting **and** the machine's verdict (✓ allowed, or ✗ with the reason).
- The filters and the summary work as in revision 1: state is kept in the URL hash, and the summary
  follows the filters.

### 9.2 Security page (one place to see everything)

| Section | Hub-controlled | Machine-controlled (read-only here, with "set on machine" hint) |
|---|---|---|
| Task approval | Default Auto/Manual, pause, per-resource exceptions | `auto_allowed` per machine |
| Collaboration | Project Standard/Isolated, workspace links (chat, resources) | `collab_ceiling`, current level per workspace |
| Remote changes | Queue a level change | `remote_collab_change` mode |
| Signatures | Owner key status | `require_signed` |
| Wake | — | Auto-wake setting and budget |
| Decisions log | Recent accepts, rejects and allow-once/always from machines | — |

Each switch shows its state and what it exposes, in one line.

### 9.3 Collaboration setup

- A Collaborate toggle and badge on the board cards.
- The readiness panel on the Chat page shows, for each session: project shared, machine ceiling and
  level, CLI version, workspace or link, session state, and whether notices are available (hooks) or
  the session polls (Codex).
- Each red item has a one-click fix (within machine limits) or the command to run at the machine.
- The stray "null" text on the Chat page is fixed.

## 10. Workspace links

- Workspaces are sealed by default, and only the owner creates links. A link sets `chat`, `resources`
  or both (owner decision).
- A `chat` link lets agents see, DM and @mention peers across it. Only the owner creates rooms that span
  workspaces, and each workspace keeps its own `#general` (owner decision).
- Removing a link triggers the cancellations in §6.1. It also removes cross-workspace room members and
  cursors, and records the change in the audit log.
- An `isolated` project never joins, whatever the links (RFC §3.2).

## 11. Left to the builder

- Per-harness probes for plan usage and account ids (best-effort, run out of the hook path).
- Visual design within the sketches.
- Pagination for large model lists.
- Retention for `resource_tasks`.
- The format of the local `cote security` interface.

## 12. Stages and tests

| Stage | Contents | Key tests |
|---|---|---|
| 0 (now) | Fix the unsigned approval bug; make `room_members` session membership explicit | Dashboard-to-Go signature verification; pruning a session does not widen access |
| 1 | `a04` resources, `resource_access`, `machine_policy`, `hub_policy`; Resources page and filters; Security page (mostly read-only); installation id; `remaining_known` | Deduplication versus access evidence; two installations sharing a hostname; unknown versus 0% |
| 2 | Notices composed into hook output; per-session `effective_mode` and `collab_level`; persisted wake budget; Collaborate toggle and readiness panel | Valid JSON with reminder and notice combined; 3-second deadline with a slow hub; two repos sharing a node with opposite modes; repeated Stop hooks |
| 3 | Tasks: `cote-task-sig-v1`, leases, `uncertain`, machine decisions, `cote security` with local rules (§6.3a), links, remote config channel | Target and scope substitution; replay; unlink during each state; crash during a claim; secret checks in results; an older CLI never sees a config change; an agent cannot loosen a rule without a TTY or a signature; rule precedence |

Before each stage is deployed: snapshot the volume, run a restore rehearsal, and deploy to staging.
RFC §5.3 and the project-ops SKILL.md are updated in stage 3.

## 13. Owner decisions (16 Dec)

| # | Decision |
|---|---|
| 1 | Approach B: first-class resource records |
| 2 | One general Auto/Manual setting with per-resource exceptions |
| 3 | Limits reported automatically and editable on the page |
| 4 | Workspace boundaries are the owner's choice: links for chat and/or resources, and rooms spanning workspaces |
| 5 | Remote collaboration-level change: both modes, local confirmation (B) as the default |
| 6 | The machine reports its own collaboration level |
| 7 | Stale approvals are re-signed on the next visit (now applies only to the owner's per-task approvals; standing approvals are removed) |
| 8 | A `chat` link lets agents see, DM and @mention; the owner creates rooms; each workspace keeps its own `#general` |
| 9 | Codex receives tasks by polling |
| 10 | Each machine decides what it accepts and reports every accept and reject to the hub |
| 11 | A rejection can be resolved at the machine: allow once, allow always, or keep rejected |
| 12 | All security settings visible on one page, which shows the hub and machine layers separately |
| 13 | Local rules per session/repository × resource (auto, allow once, allow always, always reject), set via `cote security` and the skill |
| 14 | Through the skill, agents may only tighten rules; loosening needs the owner at a terminal or a signed dashboard request (option A) |
