# HTTP API reference

The hub is PocketBase with a small set of AgentCote routes under `/api/cote/`. Most integrations should use the `cote` CLI instead of calling the API directly, because the CLI handles identity, project keys, timeouts and credential storage.

## Authentication

| Caller | How it authenticates | Notes |
|---|---|---|
| **Node** (a harness on a machine) | PocketBase auth token for its `nodes` record, sent as `Authorization: Bearer <token>` | Credentials come from enrollment; the CLI signs in and refreshes the token. A revoked node is refused even while its token is still valid |
| **Owner** | PocketBase auth token for the `users` record, after password + email code | Used by the dashboard |
| **Anonymous** | none | Only the setup and enrollment routes below accept anonymous calls |

Nodes have **no direct write access** to any PocketBase collection. They can list and view only their own workspace's projects and their own sessions, events and requests through the standard `/api/collections/...` endpoints. Every write goes through the routes below, which check the node's workspace and revocation status.

Errors are JSON: `{"error": "<code>"}`, sometimes with `detail`.

## Routes

| Method & path | Caller | Purpose |
|---|---|---|
| `GET /api/health` | anyone | PocketBase health check |
| `GET /api/cote/setup/smtp-check` | setup token | Send a test email before creating the owner |
| `POST /api/cote/setup` | setup token | Create the owner account and starter workspaces (once) |
| `POST /api/cote/enroll/start` | anonymous | Start enrollment; returns a code and a poll secret |
| `POST /api/cote/enroll/approve` | owner | Approve a code for chosen workspaces |
| `POST /api/cote/enroll/poll` | holder of the poll secret | Collect credentials (once) after approval |
| `POST /api/cote/node/revoke` | owner | Revoke a node immediately |
| `GET /api/cote/me` | node | Who am I: node ID and workspace |
| `POST /api/cote/project` | node | Create or update a project in the node's workspace |
| `POST /api/cote/event` | node | Report a session event |
| `GET /api/cote/status` | owner | Readiness and counts, for the dashboard's Doctor page |

### `POST /api/cote/setup`

```json
{ "token": "<from SETUP LINK>", "email": "owner@example.com", "password": "…", "name": "Owner",
  "workspaces": ["Acme", "Globex", "Personal"] }
```

Errors: `403 invalid_token` (wrong token, or an owner already exists), `400 email_and_password_required`, `412 smtp_required`. At most 20 workspaces are created.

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
{ "code": "KX4-92P-QA", "workspace_ids": ["<workspace id>", "…"] }
```

Spaces and dashes in the code are ignored. Five wrong codes lock the pending enrollments. Errors: `400 code_required`, `400 workspace_ids_required`.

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

### `POST /api/cote/node/revoke` (owner)

```json
{ "node_id": "…" }
```

The node is refused by every route from its next call, and live updates to it stop.

### `GET /api/cote/me` (node)

```json
{ "node_id": "…", "workspace": "<workspace id>" }
```

### `POST /api/cote/project` (node)

```json
{ "key": "github.com/acme/demo-api", "title": "Demo API", "goal": "Ship v1", "status": "Writing tests" }
```

`key` is required: the normalized git remote, or the absolute path when there is none. Text fields are limited to 1000 characters. Response: `{"project_id": "…"}`.

### `POST /api/cote/event` (node)

```json
{ "harness_session_id": "abc123", "project_key": "github.com/acme/demo-api",
  "type": "question", "payload": { "text": "Which data split?", "options": ["Held-out", "Validation"] } }
```

| `type` | Session becomes | Typical payload |
|---|---|---|
| `session.start` | Working | none |
| `status` | Working | `{"text": "<up to 5 lines>"}` |
| `turn.end` | Idle | none |
| `question` | Needs you | `{"text": "…", "options": ["…"]}` |
| `permission.request` | Needs you | `{"text": "<tool> <first 200 characters of input>"}` |
| `session.end` | Ended | none |
| `error`, `heartbeat` | unchanged | optional |

Payloads larger than 4 KB are truncated, and the response says so. The server stamps every event with its own time. Response:

```json
{ "ok": true, "event_id": "…", "session_id": "…", "project_id": "…", "truncated": false }
```

Errors: `400 invalid_event_fields`, `401` (not a node, or revoked).

### `GET /api/cote/status` (owner)

Returns `ready`, `mfa_mode`, `smtp_configured`, `backups_s3_configured`, `counts` (workspaces, active and revoked nodes, projects, sessions), `harnesses_enrolled` and a list of `checks`.

## Not part of the public API

`POST /api/cote/test/run-cron` exists only when `COTE_TEST=1`, for the test suite. The PocketBase admin API (`/api/_superusers`, `/_/`) is blocked from the public edge on Fly.io.
