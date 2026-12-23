# HTTP API reference

The hub is PocketBase with a small set of AgentCote routes under `/api/cote/`. Most integrations should use the `cote` CLI instead of calling the API directly, because the CLI handles identity, project keys, timeouts and credential storage.

## Authentication

| Caller | How it authenticates | Notes |
|---|---|---|
| **Node** (a harness on a machine) | PocketBase auth token for its `nodes` record, sent as `Authorization: Bearer <token>` | Credentials come from enrollment; the CLI signs in and refreshes the token. A revoked node is refused even while its token is still valid |
| **Owner** | PocketBase auth token for the `users` record, after password + Authenticator TOTP / recovery code (or email OTP) | Used by the dashboard |
| **Anonymous** | none | Only the setup and enrollment routes below accept anonymous calls |

Nodes have **no direct write access** to any PocketBase collection. They can list and view only their own workspace's projects and their own sessions, events and requests through the standard `/api/collections/...` endpoints. Every write goes through the routes below, which check the node's workspace and revocation status.

Errors are JSON: `{"error": "<code>"}`, sometimes with `detail`.

## Routes

| Method & path | Caller | Purpose |
|---|---|---|
| `GET /api/health` | anyone | PocketBase health check |
| `GET /api/cote/setup/info` | setup token | Check local-no-MFA vs remote MFA setup options |
| `POST /api/cote/setup/totp-init` | setup token | Generate a 160-bit TOTP secret, `otpauth://` URI, and server-rendered SVG QR data URL |
| `GET /api/cote/setup/smtp-check` | setup token | Send a test email before creating the owner (optional SMTP path) |
| `POST /api/cote/setup` | setup token | Create the owner account, MFA secret + 8 recovery codes (if TOTP), and starter workspaces (once) |
| `GET /api/cote/auth/mfa-methods` | anonymous | Report hub-level active MFA methods (`totp`, `email_otp`, `local_no_mfa`) without leaking user info |
| `POST /api/cote/auth/totp` | pending `mfaId` | Complete owner MFA using a 6-digit TOTP code or one-time recovery code |
| `POST /api/cote/auth/qr/create` | owner | Create a single-use 90 s mobile QR login session + 8-char code (`Cache-Control: no-store`) |
| `GET /api/cote/auth/qr/status` | owner | Poll QR login session status (`pending`, `used`, `revoked`, `expired`) |
| `POST /api/cote/auth/qr/revoke` | owner | Revoke one (`id`) or all pending QR login sessions for the owner |
| `POST /api/cote/auth/qr/redeem` | public (single-use) | Redeem a QR `token` or 8-char `code` for a fresh owner JWT (`Cache-Control: no-store`) |
| `POST /api/cote/auth/console/approve` | owner | Approve a `cote console` sign-in; returns a single-use code |
| `POST /api/cote/auth/console/redeem` | public (single-use) | Exchange that code and the console's verifier for a fresh owner JWT |
| `POST /api/cote/enroll/start` | anonymous | Start enrollment; returns a code and a poll secret |
| `POST /api/cote/enroll/approve` | owner | Approve a code for chosen workspaces |
| `POST /api/cote/enroll/poll` | holder of the poll secret | Collect credentials (once) after approval |
| `POST /api/cote/node/revoke` | owner | Revoke a node immediately |
| `POST /api/cote/node/token` | owner | Create a workspace-scoped node with a revocable `cote_nt_…` API token |
| `POST /api/cote/node/update` | owner | Rename a node's display `label` |
| `POST /api/cote/nodes/prune-revoked` | owner | Delete revoked nodes that have no active sessions |
| `GET /api/cote/me` | node | Who am I: node ID and workspace (also ingests `X-Cote-Mode` / `X-Cote-Version`) |
| `POST /api/cote/project` | node | Create or update a project in the node's workspace |
| `POST /api/cote/project/archive` | owner or node | Archive (or owner-unarchive) a project and end its active sessions |
| `POST /api/cote/project/delete` | owner | Permanently delete a project and all its sessions, events, requests, and messages. `keep_history: true` keeps its history entry |
| `POST /api/cote/workspace/delete` | owner | Delete a workspace (exact `confirm_name`, 409 guard unless `force: true`). `keep_history: true` keeps its projects' history entries |
| `POST /api/cote/event` | node | Report a session event (also ingests `X-Cote-Mode` / `X-Cote-Version`) |
| `GET /api/cote/sessions` | owner or node | List active sessions (owner: all or `?workspace=`; node: strictly own workspace) |
| `GET /api/cote/status` | owner | Readiness and counts, for the dashboard's Doctor page |
| `GET /api/cote/debug` | owner | Redacted hub diagnostic snapshot (`queue_counts`, recent sessions/messages, nodes; `no-store`) |
| `GET /api/cote/export` | owner | Redacted JSON export of workspaces, projects, sessions, nodes, webhooks, and audit logs (`no-store`) |
| `POST /api/cote/webhooks/test` | owner | Send a test alert to a configured `alert_webhooks` record |
| `GET /api/cote/account` | owner | Owner account profile, MFA status, and remaining recovery codes (`Cache-Control: no-store`) |
| `POST /api/cote/account/password` | owner | Change owner password, invalidate other sessions, and return a fresh token (`Cache-Control: no-store`) |
| `POST /api/cote/account/sessions/revoke-others` | owner | Rotate owner `tokenKey`, revoke pending QR sessions, and return a fresh JWT (`Cache-Control: no-store`) |
| `POST /api/cote/account/totp/init` | owner | Generate a new candidate TOTP secret + SVG QR without replacing the active secret (`Cache-Control: no-store`) |
| `POST /api/cote/account/totp/confirm` | owner | Verify a 6-digit code for the new secret, replace/enable TOTP, and issue 8 new recovery codes (`Cache-Control: no-store`) |
| `POST /api/cote/account/totp/recovery-codes` | owner | Regenerate 8 single-use recovery codes, invalidating previous ones (`Cache-Control: no-store`) |
| `POST /api/cote/message` | owner | Queue an `instruct`, `answer`, or `stop` message for an active session |
| `POST /api/cote/message/update` | owner | Edit a `queued` message before a node leases it |
| `POST /api/cote/message/cancel` | owner | Cancel a `queued` or `ambiguous` owner message |
| `POST /api/cote/session/end` | owner | Mark an active session `ended` and close any open requests |
| `POST /api/cote/sessions/clear-stale` | owner | End all stale sessions (optional `workspace_id`) and close open requests |
| `POST /api/cote/lease` | node | Atomically lease due queued messages for a session (`stop`-first, 60 s `lease_gen`) |
| `POST /api/cote/ack` | node | Acknowledge leased messages with exact `lease_gen` match |

### Collaboration, memory, claims and resources

These routes are new in 1.1. Node routes for chat, peers, memory and claims take `project_key` and an optional `session_id` (default: the latest live session of that project on this node), and need the project to be **Standard** and not archived, with a session that hasn't ended. The collaboration level (`off`, `info`, `act`) is a local setting that the CLI enforces on each machine; the hub doesn't check it. Agent text that matches common key or token patterns is refused with `400 secret_rejected` (best effort). On an older hub these routes return `404`, or the dashboard page with `200`; the CLI recognises both and says the hub needs an upgrade. 1.1 beta hubs answer `view` on `chat/action` with `400 invalid_action_request`, which the CLI also reports as an upgrade.

| Method & path | Caller | Purpose |
|---|---|---|
| `GET /api/cote/chat/rooms` | node | Rooms this session can read, with unread counts (posts from this machine in this project are not unread) |
| `GET /api/cote/chat/messages` | node | Messages in a room after `since`, or after the read cursor with `unread=1` (leaving out this node's own posts in this project); `ack_read=1` advances the cursor, which is kept per room, node and project; `limit` defaults to 50, at most 100 |
| `POST /api/cote/chat/send` | node | Post a `note`, `ask`, `answer`, `handoff`, `review` or `action` (cut at 4,000 bytes; 10 per minute per node, 30 agent posts per minute per room). A paused room refuses posts with `409 room_paused` |
| `GET /api/cote/chat/members` | owner or node | Members of a direct or group room |
| `POST /api/cote/chat/action` | node | `view`, `claim`, `done` or `cancel` an approved action card. `view` changes nothing and also works on finished cards. `claim`, `done` and `cancel` need `expected_body`, the card text the caller checked (`409 card_changed` if it differs). Only the claiming session can mark it `done`; `cancel` works on an open card, your own claim, or a claim whose session was deleted; changing a finished card returns `409 card_closed` |
| `GET /api/cote/peers` | node | Sessions that haven't ended in Standard projects of the node's workspace, including the caller (`is_self`) |
| `GET /api/cote/chat/overview` | owner | Rooms, held posts and cards for the Chat page |
| `POST /api/cote/chat/room/create` | owner | Create a direct or group room |
| `POST /api/cote/chat/room/members` | owner | Add or remove room members |
| `POST /api/cote/chat/room` | owner | Change a room's policy (`open`, `moderated`, `paused`), turn budget or archive state |
| `POST /api/cote/chat/moderate` | owner | Approve or reject a held post or action card. With a signing key set, approving a card needs a `cote-room-sig-v1` signature (the hub checks it is present; machines verify it) |
| `POST /api/cote/chat/owner-send` | owner | Post as the owner (published at once, not rate-limited, resets the room's turn count). With a signing key set, an owner's action card is held for a signed approval (`needs_approval: true`) |
| `POST /api/cote/project/sensitivity` | owner | Set a project to `isolated` (default) or `standard` |
| `GET /api/cote/memory` | node | Published memory entries, each with `owner_verified` |
| `POST /api/cote/memory/propose` | node | Propose an entry (`decision`, `contract`, `gotcha`, `rule`; cut at 2,000 bytes) |
| `GET /api/cote/memory/all` | owner | Entries that aren't archived, including proposals (at most 300) |
| `POST /api/cote/memory/save` | owner | Create or edit an entry |
| `POST /api/cote/memory/verify` | owner | `verify`, `publish`, `unverify` or `archive` an entry. `verify` needs `expected_body` and `expected_category`, the text and category you reviewed; if either changed since, it returns `409 memory_changed` |
| `GET /api/cote/claims` | node | Live claims in the node's workspace |
| `GET /api/cote/claims/all` | owner | Claims that haven't expired (at most 300) |
| `POST /api/cote/claim` | node | Claim a branch or file for `ttl_min` minutes (default 30, at most 240) |
| `POST /api/cote/claim/release` | node | Release a claim |
| `POST /api/cote/resources/report` | node | Report hardware, local models, CLIs, API-key presence, quotas, session items and the machine's own limits. Sends `X-Cote-Install`; a node keeps its first installation id, and a report with a different valid id gets `409 installation_mismatch` (a missing or malformed id is not refused yet, see [known issues](../known-issues.md)) |
| `GET /api/cote/resources` | owner | Resources and limits for the Resources page. Models that Ollama runs in its cloud have the kind `hosted_model`. Rows of revoked or deleted machines and archived rows are left out unless `gone=1` |
| `POST /api/cote/resources/edit` | owner | Edit a limit or label (held until a newer report for that field) |
| `POST /api/cote/resources/merge` | owner | Show two rows as one (display only; access still comes from each node's reports) |
| `POST /api/cote/resources/quota` | owner | Set a plan limit by hand |
| `GET /api/cote/security/overview` | owner | Hub settings and each machine's reported limits, for the Security page |

### Project history (Portfolio)

| Route | Who | Does |
|---|---|---|
| `GET /api/cote/portfolio?year=2026` | owner | Projects started that year with their repos and log, the year's counts, what needs an answer, and stopped projects. Without `year`, all years |
| `POST /api/cote/portfolio/state` | owner | `{id, action}`. `set` takes `state` (`active`, `paused`, `dropped`, `done`, `hidden`), `reason` (required for `paused` and `dropped`) and `note`. `continue` keeps an active project and asks again after 30 quiet days. `confirm` and `dismiss` answer a suggestion and need its `proposal_at`; without an open suggestion, `dismiss` answers the "new work" question for 24 hours |
| `POST /api/cote/portfolio/edit` | owner | `{id}` plus any of `title`, `started_on` (`YYYY-MM-DD`) and `note`. An empty title or date goes back to the automatic one |
| `POST /api/cote/portfolio/join` | owner | `{into, from}`: move `from`'s repos and log into `into`. Same workspace only |
| `POST /api/cote/portfolio/split` | owner | `{id, key}`: give one repo its own entry again. Returns its `id` |
| `POST /api/cote/portfolio/erase` | owner | `{id}`: erase an entry whose repos are no longer on the hub |
| `POST /api/cote/portfolio/propose` | node | `{project_key, state, reason, note}` for a project in the node's own workspace, `state` being `paused`, `dropped` or `done`. Stored as a suggestion. Returns only `{"ok": true}` |

Reasons: `too_hard`, `too_expensive`, `waiting`, `no_demand`, `no_time`, `replaced`, `other`. Notes can be up to 500 characters. Text that looks like a key gets `400 secret_rejected`. A suggestion that changed since you read it gets `409 proposal_changed`. Days and years are in UTC.

### `GET /api/cote/setup/info`

Requires a valid unused setup token in `X-Setup-Token` (or `?token=`) while no owner exists. Returns `200 {"ok": true, "local_no_mfa": false, "smtp_configured": false, "default_mfa_method": "totp"}`.

Errors: `403 invalid_token`, `403 already_initialized`.

### `POST /api/cote/setup/totp-init`

Requires a valid unused setup token (`X-Setup-Token` header or JSON `token`) while no owner exists. Optional JSON `email` sets the account label in the QR URI. Returns `200` (`Cache-Control: no-store`):

```json
{ "secret": "<32-char Base32>", "otpauth_uri": "otpauth://totp/…", "qr_svg_data_url": "data:image/svg+xml;base64,…" }
```

Errors: `403 invalid_token`, `403 already_initialized`.

### `GET /api/cote/setup/smtp-check`

Requires a valid unused setup token in the `X-Setup-Token` header (or `?token=` query parameter) while no owner exists. Sends a test email via the configured SMTP server and returns `200 {"ok": true}`.

Errors: `403 invalid_token`, `403 already_initialized`, `412 smtp_required`, `502 smtp_failed`.

### `POST /api/cote/setup`

```json
{ "token": "<from SETUP LINK>", "email": "owner@example.com", "password": "…", "name": "Owner",
  "workspaces": ["Acme", "Globex", "Personal"],
  "mfa_method": "totp", "totp_secret": "<from totp-init>", "totp_code": "123456" }
```

- With `mfa_method: "totp"` (no SMTP required): verifies `totp_secret` and `totp_code`, stores the secret and 8 SHA-256-hashed recovery codes in `totp_secrets`, and returns `recovery_codes` **once** (`Cache-Control: no-store`). A bad `totp_code` returns `400 invalid_totp_code` without consuming the setup token.
- With `mfa_method: "email_otp"` (or omitted off-localhost): requires configured SMTP (`412 smtp_required` if missing).
- With loopback `COTE_LOCAL_NO_MFA=1`: creates password-only owner (`mfa_required: false`, `mfa_method: "none"`).

Errors: `403 invalid_token`, `403 already_initialized`, `400 email_and_password_required`, `400 invalid_totp_code`, `412 smtp_required`. At most 20 deduplicated starter workspaces are created (`workspaces_created` in the `200` response).

### `GET /api/cote/auth/mfa-methods`

Returns `200 {"totp": true, "email_otp": false, "local_no_mfa": false}` so `#/login` knows which second-factor prompt to show after password verification. Leaks no user identifiers.

### `POST /api/cote/auth/totp`

```json
{ "mfaId": "<from 401 auth-with-password>", "code": "123456" }
```

Accepts either a 6-digit RFC 6238 TOTP code (±1 30-second window, with `last_used_step` replay protection) or one of the 8 single-use recovery codes (`XXXX-XXXX`). On success, delegates to PocketBase's native `RecordAuthResponse` to complete MFA and return `200 {"token": "…", "record": {…}, "meta": {…}}` (`meta.recovery_used` and `meta.recovery_codes_remaining` are included when a recovery code is consumed). Five failed attempts against an `mfaId` invalidate that MFA session and return `429 mfa_locked`.

Errors: `400 mfa_and_code_required`, `401 invalid_or_expired_mfa`, `401 invalid_totp_code`, `429 mfa_locked`.

### `POST /api/cote/auth/qr/create` (owner)

Creates a single-use, short-lived (default 90 s, override with `COTE_QR_LOGIN_TTL_SEC` up to 600 s) QR login session bound to the owner's current `tokenKey` (at most 5 concurrent pending sessions per user; oldest is evicted). Returns `200` (`Cache-Control: no-store`):

```json
{ "id": "…", "code": "ABCD-EFGH", "login_url": "https://hub/#/login?qr=…",
  "qr_svg_data_url": "data:image/svg+xml;base64,…", "expires_at": "…", "ttl_sec": 90 }
```

### `GET /api/cote/auth/qr/status?id=<id>` (owner)

Returns `200` (`Cache-Control: no-store`) with `{"id": "…", "status": "pending|used|revoked|expired", "expires_at": "…"}`. Errors: `400 id_required`, `404 not_found`.

### `POST /api/cote/auth/qr/revoke` (owner)

Body: `{"id": "<id>"}` (or `{}` to revoke all pending QR sessions for the owner). Returns `200 {"ok": true, "revoked": 1}` (`Cache-Control: no-store`).

### `POST /api/cote/auth/qr/redeem` (public, single-use)

```json
{ "token": "<from QR login_url>" }
```
or
```json
{ "code": "ABCD-EFGH" }
```

Atomically consumes the pending QR session (constant-time hash comparison) and issues a fresh owner JWT (`200 {"ok": true, "token": "…", "record": {…}}`, `Cache-Control: no-store`). Fails if the owner's `tokenKey` changed after creation. Five failed code attempts revoke all pending QR sessions and return `429 qr_code_locked`. Errors: `400 token_or_code_required`, `401 invalid_or_expired_qr`, `429 qr_code_locked`.

### `POST /api/cote/auth/console/approve` (owner)

```json
{ "challenge": "<base64url SHA-256 of the console's verifier, 43 characters>" }
```

Called by the dashboard's `#/console` page when you click **Approve**. Returns `200 {"code": "…"}` (`Cache-Control: no-store`). The code works once, for 60 s (`COTE_CONSOLE_LOGIN_TTL_SEC`), and is bound to the challenge and the owner's current `tokenKey`. At most 5 wait per owner; the oldest is dropped. Errors: `400 invalid_challenge`, `401 authentication_required`, `403 owner_access_required`.

### `POST /api/cote/auth/console/redeem` (public, single-use)

```json
{ "code": "…", "verifier": "…" }
```

Returns `200 {"ok": true, "token": "…", "record": {…}}` (`Cache-Control: no-store`) if the SHA-256 of `verifier` matches the approved challenge. Any attempt with a code uses it up. Error: `401 invalid_or_expired_code`.

### `POST /api/cote/enroll/start`

```json
{ "machine": "laptop", "harness": "claude-code" }
```

Response `200`:

```json
{ "enroll_id": "…", "code": "KX492PQA", "poll_secret": "…", "expires": "2026-01-01 10:10:00.000Z" }
```

Errors: `400 invalid_machine_or_harness`, `429 too_many_pending_enrollments`. Codes expire after `COTE_ENROLL_TTL_SEC` (default 600).

### `POST /api/cote/enroll/approve` (owner)

```json
{ "code": "KX4-92P-QA", "workspace_ids": ["<workspace id>"], "create_workspaces": ["Acme", "Personal"] }
```

Spaces and dashes in the code are ignored. `create_workspaces` is optional (up to 20 names, case-insensitively deduplicated against existing workspaces and created atomically inside the approval transaction); at least one existing or newly created workspace is required. Five wrong codes lock active pending enrollments.

Errors: `400 code_required`, `400 workspace_ids_required`, `400 invalid_workspace`, `401` (unauthenticated), `403` (not owner or `invalid_code`), `410 enrollment_expired` / `enrollment_not_pending`, `423 enrollment_locked`.

### `POST /api/cote/enroll/poll`

```json
{ "enroll_id": "…", "poll_secret": "…" }
```

| Response | Meaning |
|---|---|
| `200 {"status":"pending"}` | Not approved yet; poll again |
| `200 {"status":"approved","credentials":[…]}` | One credential set per approved workspace. **Returned exactly once**; the server then deletes them |
| `403 invalid_poll` | Wrong ID or secret |
| `410 enrollment_expired` | Too late; start again |
| `410 enrollment_unavailable` | Already collected or locked |

### `POST /api/cote/node/revoke` (owner)

```json
{ "node_id": "…" }
```

The node is refused by every route from its next call, and live updates to it stop.

### `POST /api/cote/node/token` (owner)

```json
{ "machine": "antigravity-cloud", "harness": "antigravity", "workspace_id": "<workspace id>" }
```

Creates a workspace-scoped node with a SHA-256-hashed revocable API token (`cote_nt_…`) for cloud sandboxes (Antigravity Remote Agents Network Secrets, Claude/Codex Cloud) and headless Linux/GPU servers. Returns `200` (`Cache-Control: no-store`) with `{"node_id", "workspace_id", "workspace_name", "machine", "harness", "token"}` **once**. Authenticate node calls via `X-Cote-Node-Token: cote_nt_…` (or `Authorization: Bearer cote_nt_…`). Revoking the node via `POST /api/cote/node/revoke` clears the token hash and invalidates it immediately.

### `POST /api/cote/node/update` (owner)

```json
{ "node_id": "…", "label": "Work MacBook" }
```

Updates a node's display `label` (max 100 chars; empty string clears it). Returns `200 {"ok": true, "node_id": "…", "label": "Work MacBook"}`.

### `POST /api/cote/nodes/prune-revoked` (owner)

Deletes all revoked nodes that have no active (`working`, `needs_you`, `idle`, `stale`) sessions. Returns `200 {"ok": true, "pruned": 2}`.

### `GET /api/cote/version`

Public endpoint returning `200 {"server_version": "1.3.0", "latest_cli_version": "…", "release_repo": "fivationhq/agentcote"}` for CLI update checks and the dashboard's version label. `server_version` is the `COTE_VERSION` env var if set, otherwise the `VERSION` file baked into the image, otherwise `dev`. `cote doctor` warns when it is older than the CLI needs.

### `GET /api/cote/me` (node)

```json
{ "node_id": "…", "workspace": "<workspace id>" }
```

### `POST /api/cote/project` (node)

```json
{ "key": "github.com/acme/demo-api", "title": "Demo API", "goal": "Ship v1", "status": "Writing tests" }
```

`key` is required: the normalized git remote, or the absolute path when there is none. On create, `title` (max 200, defaults to last path segment), `goal` (max 1000), and `status` (max 1000) are stored. On update of an existing project, **only `status` is modified** (and an archived project is unarchived; nodes cannot overwrite `title`, `goal`, `workspace`, or `env`). Response: `{"project_id": "…"}`.

### `POST /api/cote/project/archive` (owner or node)

- **Owner:** `{ "project_id": "…", "archived": true }` (default `true`; pass `false` to unarchive). Returns `404 project_not_found` if missing.
- **Node:** `{ "key": "github.com/acme/demo-api" }` (scoped strictly to the node's own workspace; always archives, never unarchives). Returns `200 {"found": false, "archived": false, "sessions_ended": 0}` if not registered in that workspace.

When `archived` is set to `true`, all active sessions for the project are marked `ended`, open `requests` are closed, and `queued`/`leased` `messages` are cancelled. Passive `POST /api/cote/event` calls for an archived project return `200 {"ok": true, "ignored": true, "reason": "project_archived", "project_id": "…"}` without creating new sessions.

### `POST /api/cote/project/delete` (owner)

```json
{ "project_id": "…", "keep_history": true }
```

`keep_history` is optional. Only `true` keeps the project's entry on the Portfolio page; anything else, or leaving it out, erases it. So does deleting the record through the collection API. If the entry also holds other repos, only this repo's part is erased.

Strictly owner-only (`401` unauthenticated, `403` for nodes). Atomically deletes all `messages`, `requests`, `events`, and `sessions` belonging to the project, then deletes the project itself. Response: `200 {"deleted": true, "project_id": "…", "sessions_deleted": 1}`.

### `POST /api/cote/event` (node)

```json
{ "harness_session_id": "abc123", "project_key": "github.com/acme/demo-api",
  "type": "question", "payload": { "text": "Which data split?", "options": ["Held-out", "Validation"] } }
```

| `type` | Session becomes | Typical payload |
|---|---|---|
| `session.start` | Working | none |
| `status` | Working | `{"text": "<up to 5 lines>"}` |
| `turn.end` | Idle | optional `{"agents_waiting": true}`: a background agent still waits for a permission, so an open permission prompt stays open and the session stays on Needs you |
| `question` | Needs you | `{"text": "…", "options": ["…"]}` |
| `permission.request` | Needs you | `{"text": "<tool> <first 200 characters of input>"}` |
| `session.end` | Ended | none |
| `error` | `idle` | `{"text": "…"}`: why the turn ended |
| `heartbeat` | unchanged | optional. `{"question_done": true, "text": "<the question>"}` closes the open question with that text, and `{"permission_done": true}` closes the open permission prompts. If nothing is open afterwards, a `needs_you` session is `working` again |

Payloads larger than 4 KB are truncated, and the response says so. The server stamps every event with its own time. Response:

```json
{ "ok": true, "event_id": "…", "session_id": "…", "project_id": "…", "truncated": false }
```

An event that waited on the machine because the hub couldn't be reached has `"held_ms"`: how long it waited (at most 7 days). If the hub already has that event, or a newer one of the session, it answers `200` with `"ignored": true, "reason": "superseded"` and changes nothing.

A hook that will wait for the answer to its `question` sends `"waits": true`. While a console is open, nothing else is given that answer in the first 10 seconds, so the hook has time to start its [request-specific lease](#post-apicotelease-node).

For a `question`, the response also has `request_id` (the new request) and `console_open` (`true` if a `cote console` asked for sessions in the last 20 seconds).

Errors: `400 invalid_event_fields`, `401` (not a node, or revoked).

### `GET /api/cote/status` (owner)

Returns `ready`, `mfa_mode`, `smtp_configured`, `backups_s3_configured`, `counts` (`workspaces`, `active_nodes`, `revoked_nodes`, `projects`, `active_sessions`, `total_sessions`), `harnesses_enrolled` and an ordered list of `checks`.

### `GET /api/cote/account` (owner)

Returns `200` (`Cache-Control: no-store`):

```json
{ "email": "owner@example.com", "name": "Owner", "totp_enabled": true,
  "recovery_codes_remaining": 8, "smtp_configured": false, "local_no_mfa": false }
```

### `POST /api/cote/account/password` (owner)

```json
{ "current_password": "…", "new_password": "…", "new_password_confirm": "…" }
```

Verifies `current_password`, updates the password (minimum 8 characters), invalidates other sessions, and returns `200` (`Cache-Control: no-store`) with `{"ok": true, "token": "…", "record": {…}, "message": "…"}`.

Errors: `400 invalid_json` / `password_too_short` / `password_mismatch`, `403 invalid_current_password`.

### `POST /api/cote/account/totp/init` (owner)

```json
{ "current_password": "…" }
```

Verifies `current_password` and returns `200` (`Cache-Control: no-store`) with `{"secret": "…", "otpauth_uri": "…", "qr_svg_data_url": "…"}`. Does **not** replace any existing authenticator secret until confirmed.

Errors: `400 invalid_json`, `403 invalid_current_password`.

### `POST /api/cote/account/totp/confirm` (owner)

```json
{ "current_password": "…", "totp_secret": "…", "totp_code": "123456" }
```

Verifies `current_password` and the 6-digit `totp_code` against `totp_secret`, atomically replaces (or enables) the owner's `totp_secrets` record, and returns `200` (`Cache-Control: no-store`) with `{"ok": true, "recovery_codes": […], "recovery_codes_remaining": 8, "message": "…"}`.

Errors: `400 invalid_json` / `invalid_totp_secret` / `invalid_totp_code`, `403 invalid_current_password`.

### `POST /api/cote/account/totp/recovery-codes` (owner)

```json
{ "current_password": "…" }
```

Verifies `current_password`, replaces the owner's recovery code hashes with 8 fresh single-use codes, and returns `200` (`Cache-Control: no-store`) with `{"ok": true, "recovery_codes": […], "recovery_codes_remaining": 8, "message": "…"}`.

Errors: `400 invalid_json` / `totp_not_enabled`, `403 invalid_current_password`.

### `POST /api/cote/message` (owner)

```json
{ "session_id": "…", "kind": "answer", "choice": "Held-out", "body": "Held-out", "request_id": "…" }
```

Queues an owner message (`kind`: `instruct`, `answer`, or `stop`) with a monotonic `seq` and 24-hour expiry. An `instruct` or `answer` is delivered only while the session is in the project it was in when the message was queued. Rejects `ended` sessions (`400 session_ended`). When `kind` is `answer`, closes the question it answers; other open questions stay open. Returns `200 {"message_id": "…", "seq": 1, "status": "queued"}`.

Optional `"expect": {"project_id": "…", "request_id": "…"}` says what the owner was looking at. The message is only queued if the session is still in that project and `request_id` is its newest open question. For an instruction, `request_id` is `""` and no question may be open. Otherwise nothing is queued: `409 session_changed`. A top-level `request_id` that differs from the one in `expect` returns `400 request_id_conflict`.

For an `answer` the response also has `waiting`: `true` if the session has asked for this answer in the last 10 seconds, so it normally gets it at once; `false` if not, so it normally reads it when its turn ends. It is no proof of delivery. An answer without a `request_id` is linked to the session's newest open question.

### `POST /api/cote/message/update` (owner)

```json
{ "message_id": "…", "body": "Revised instruction" }
```

Atomically updates a message's `body` (and optional `choice`) **only while `status === "queued"`**. If a node has already leased or acknowledged the message, returns `409 {"error": "message_not_editable", "status": "leased"}`.

### `POST /api/cote/message/cancel` (owner)

```json
{ "message_id": "…" }
```

Cancels a `queued` or `ambiguous` message (`status: "cancelled"`). Returns `200 {"ok": true, "status": "cancelled"}`.

### `POST /api/cote/session/end` (owner)

```json
{ "session_id": "…" }
```

Marks a session `ended` and closes any open `requests` on that session. Returns `200 {"ok": true}`.

### `POST /api/cote/lease` (node)

```json
{ "harness_session_id": "abc123", "project_key": "github.com/acme/demo-api", "limit": 5 }
```

Resolves the active session owned by the calling node, marks expired `queued` messages as `expired` and expired `leased` messages as `ambiguous` (never silently redelivered), and leases up to `limit` (1–10) due messages with `stop` prioritized first. Returns `200 {"session_id": "…", "lease_gen": "…", "messages": […]}`. An answer carries `question`, the first 300 characters of the question it belongs to. The signature doesn't cover that field.

With `"request_id": "…"` the call returns only the answer to that question, for a session that waits for it. The response then also has `request_open` and `console_open`. An answer whose earlier reply got lost is returned again until it is acknowledged or its lease runs out. For 10 seconds after such a call, ordinary `lease` calls skip this answer.

### `POST /api/cote/ack` (node)

```json
{ "message_ids": ["…"], "lease_gen": "…" }
```

Atomically marks the leased messages `acked` after verifying node ownership and exact `lease_gen` match (`409 lease_generation_mismatch` on stale generation, `403` on wrong node). Returns `200 {"acked": 1}`.

### `POST /api/cote/workspace/delete` (owner)

```json
{ "workspace_id": "…", "confirm_name": "Acme", "force": false, "keep_history": true }
```

Requires exact `confirm_name` match. If the workspace still has active (non-archived) projects and `force` is not `true`, returns `409 {"error": "workspace_has_active_projects", "active_projects": N}`. Otherwise performs a transactional cascade delete of the workspace's projects, sessions, events, requests, messages, nodes, and the workspace itself. `keep_history` works as for a project.

### `GET /api/cote/sessions` (owner or node)

Lists active sessions.

- **Owner:** returns all active sessions across workspaces, or filters by `?workspace=<id-or-name>`. Each has `last_status`, and the response has `"console": 1` to show that `/api/cote/message` understands `expect`. `?console=1` tells the hub that a console is open for the next 20 seconds.
- **Node** (JWT or `X-Cote-Node-Token`): strictly scoped to `node.workspace` (ignores cross-workspace queries).

### `GET /api/cote/debug` (owner)

Returns a redacted hub diagnostic snapshot (`200`, `Cache-Control: no-store`): `server_version`, `mfa_mode`, `stale_threshold_min`, `now`, `queue_counts` (`queued`/`leased`/`acked`/`expired`/`cancelled`/`ambiguous`), `recent_sessions` (up to 15), `recent_messages` (metadata + `body_len`, never raw body), and active `nodes` (with `has_api_token` boolean, never hashes or secrets).

### `GET /api/cote/export` (owner)

Returns a clean, redacted JSON snapshot (`200`, `Cache-Control: no-store`) of `workspaces`, `projects`, `sessions`, `nodes` (no `api_token_hash`, passwords, or `tokenKey`), `alert_webhooks`, `audit_logs`, and the project history (`portfolio`, `portfolio_sources`, `portfolio_log`, `work_days`).

### `POST /api/cote/webhooks/test` (owner)

```json
{ "webhook_id": "…" }
```

Dispatches a test alert to the specified `alert_webhooks` record (3 s timeout) and returns `200 {"ok": true, "status_code": 200, "detail": "…"}`. Errors: `400 webhook_id_required`, `404 webhook_not_found`.

### `POST /api/cote/account/sessions/revoke-others` (owner)

Rotates the owner's `tokenKey` (invalidating all other logged-in browsers/devices), revokes any pending QR login sessions, and returns a fresh JWT and user record (`200`, `Cache-Control: no-store`).

### `POST /api/cote/sessions/clear-stale` (owner)

```json
{ "workspace_id": "<optional>" }
```

Marks all `stale` sessions (optionally scoped to `workspace_id`) as `ended` and closes any open requests. Returns `200 {"ok": true, "cleared": N}`.

### `GET /api/cote/signing-key` (owner or active node)

Returns `{ enabled, key_id, public_key, rotated_at }` (`Cache-Control: no-store`). Owner requests also include `has_backup` and `encrypted_backup` (zero-knowledge PBKDF2-SHA256 + AES-256-GCM ciphertext); node requests **never** receive `encrypted_backup`. Nodes can also send `X-Cote-Signed: required|pinned|off` alongside `X-Cote-Mode` and `X-Cote-Version` telemetry headers.

### `POST /api/cote/account/signing-key` (owner)

```json
{ "public_key": "<base64url-32B>", "encrypted_backup": "<optional-json>" }
```

Validates the 32-byte raw Ed25519 public key, computes the canonical 16-char uppercase hex `key_id`, upserts `signing_keys`, logs a redacted `signing_key.set`/`signing_key.rotate` audit entry, and returns `200 { ok, enabled, key_id, public_key, has_backup, rotated_at }`.

### `POST /api/cote/account/signing-key/disable` (owner)

```json
{ "current_password": "…" }
```

Password-confirmed removal of `signing_keys`. Returns `403 invalid_current_password` on mismatch, or `200 { ok: true, enabled: false }`.

## Additional Collections

- **`signing_keys`** (all direct collection rules `null`; accessed exclusively via `/api/cote/signing-key` and `/api/cote/account/signing-key*`): stores each owner's Ed25519 `public_key`, `key_id`, optional zero-knowledge `encrypted_backup`, and `rotated_at`. Signed `messages` carry `sig_version`, `sig_key_id`, `sig_nonce`, `sig_at`, `sig_expires`, and `signature` across `/api/cote/message`, `/api/cote/message/update`, and `/api/cote/lease`.
- **`alert_webhooks`** (owner-only CRUD; anonymous and nodes denied): stores outbound webhook targets (`name`, `url` — `https://` required, `kind`: `slack` | `discord` | `ntfy` | `generic`, `events`: `needs_you` / `error` / `stale`, `enabled`, `last_status`, `last_sent_at`). Dispatched asynchronously with a 3 s timeout on matching state transitions.
- **`audit_logs`** (owner list/view only; all write/delete rules `null` — server-written only): redacted audit trail covering QR login create/redeem/revoke, node enroll/revoke/rename/prune, owner messages, session end/clear-stale, revoke-other-sessions, workspace delete, and project archive/delete. Automatically pruned daily (`0 3 * * *`) alongside old `events`, terminal `messages` and chat messages based on `COTE_RETENTION_DAYS` (default `90`, `0` disables).
- **`portfolio`**, **`portfolio_sources`**, **`portfolio_log`**, **`work_days`** (owner list/view only; written only by the hub): project history. One entry per project, its repos, its state changes, and the days with recorded work. Not affected by `COTE_RETENTION_DAYS`.

## Not part of the public API

`POST /api/cote/test/run-cron` exists only when `COTE_TEST=1`, for the test suite. The PocketBase admin API (`/api/_superusers`, `/_/`) is blocked from the public edge on Fly.io.
