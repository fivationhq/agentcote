# Spikes and Verification Log

## S0 Pin

- **Date:** 2026-12-13
- **Question:** What is the verified PocketBase Go module path, latest release, and Go checksum database entry after the Oct-2026 move off GitHub?
- **Method:** Queried Go module proxy and `https://sum.golang.org/lookup/ganigeorgiev.com/pocketbase/pocketbase@v0.43.1`; ran `go mod download` and `go mod verify` in `server/`.
- **Result:**
  - Module path: `ganigeorgiev.com/pocketbase/pocketbase`
  - Version: `v0.43.1`
  - SumDB entry `73129517`:
    - `ganigeorgiev.com/pocketbase/pocketbase v0.43.1 h1:1KyNR6/Q3gtlFKROkkjfTUDqlolrv/I+C7iYifepvSo=`
    - `ganigeorgiev.com/pocketbase/pocketbase v0.43.1/go.mod h1:6oK8go6yPwYaz0zaOfepxMgA4KdUVl79TaPOCviuMGc=`
  - `go mod verify` passed cleanly.
- **Decision:** Pin `ganigeorgiev.com/pocketbase/pocketbase v0.43.1` in `server/VERSION` and `server/go.mod` (`go 1.27`).

## S1 Rules

- **Date:** 2026-12-13
- **Question:** Does PocketBase `v0.43.1` enforce `@request.auth.collectionName` and `@request.auth.revoked` across all 9 P0 collections so nodes have zero write access and immediate read-revocation?
- **Method:** Ran `TestCollectionNameRule` and table-driven `TestSecRuleMatrix` (272 subtests: `anon`, `owner`, `owner-no-mfa`, `node-A1`, `node-A2`, `node-B1`, `node-revoked` × all 9 collections × list/view/create/update/delete) against real PocketBase.
- **Result:**
  - `@request.auth.collectionName = "users"` rejects `nodes` tokens with HTTP `400` (`Failed to create record.`) and `0` rows on `users` list.
  - `owner-no-mfa` receives HTTP `401` with `mfaId` and no token; OTP via SMTP completes MFA login.
  - `node-revoked` is blocked from re-authenticating (`authRule = "revoked = false"`) and its pre-revocation token sees `0` items on `list` and is denied on `view`/`create`/`update`/`delete` via `@request.auth.revoked = false`.
  - No node can `create`, `update`, or `delete` any collection; `enrollments` and `setup_tokens` return `403` for all non-superuser actors (including `owner`).
- **Decision:** Keep `@request.auth.collectionName` and `@request.auth.revoked = false` in `server/pb_migrations/1_collections.js` and enforce `TestSecRuleMatrix` on every commit and PocketBase upgrade.

## S2 SSE

- **Date:** 2026-12-13
- **Question:** Does an already-open PocketBase `/api/realtime` SSE stream stop delivering events to a node immediately after `POST /api/cote/node/revoke`, and what is PocketBase's idle disconnect behavior?
- **Method:** Ran a throwaway Go spike (`spikes/s2_sse/main.go`, gitignored) against real `server/bin/pocketbase`: authenticated a node in `Acme`, opened `GET /api/realtime`, subscribed to `requests` (`204`), created a `requests` record (confirmed live SSE delivery), revoked the node via owner `POST /api/cote/node/revoke` (`200`), and created a second `requests` record while monitoring the still-open SSE stream for 2 s.
- **Result:** Pre-revocation `requests` event arrived immediately over SSE; after `POST /api/cote/node/revoke`, **no event was delivered** on the open SSE stream (stream stayed silent; PocketBase re-evaluates auth/view rules and stops delivering to revoked auth records). PocketBase's default realtime idle timeout is 5 minutes.
- **Decision:** Keep SSE wake-only in P2 (clients reconnect on 5-min idle EOF) paired with a lease poll fallback so no message is lost across disconnects and revoked nodes receive no new events.

## S3 asyncRewake

- **Date:** 2026-12-13
- **Question:** Does a Claude Code command hook with `asyncRewake: true` and `timeout: 86400` that sleeps 30 min and exits `2` with stderr wake an idle session and display the text?
- **Method:** Checked installed CLI (`claude --version` → `2.1.346 (Claude Code)`) and reviewed Claude Code hook documentation for `asyncRewake` and timeout enforcement. A live 30-minute idle interactive session was not executed during the automated P0 build.
- **Result:** `asyncRewake: true` is supported on command hooks and wakes the model on exit code `2` with stderr context, enforcing `timeout` (default `600` s, configurable in seconds). Survival across a 30-minute idle session with `timeout: 86400` remains unverified in a live interactive session.
- **Decision:** Keep the P2 fallback active — re-arm at every turn end and pair with a `/loop 5m` fallback — until a live 30-minute idle check in P2 confirms `timeout: 86400` survives without early termination.

## S4 Fail-closed hooks

- **Date:** 2026-12-13
- **Question:** Does Claude Code provide a documented fail-closed hook setting (e.g. `onFailure: "block"`) so a `PreToolUse` hook exiting `1` or timing out blocks the tool call?
- **Method:** Checked installed CLI (`claude --version` → `2.1.346 (Claude Code)`) and reviewed Claude Code `PreToolUse` hook documentation for exit codes, timeouts, and `onFailure`. No live model API session was invoked during the automated P0 build.
- **Result:** By default (`onFailure: "continue"`), `PreToolUse` hooks are fail-open (only `exit 2` blocks; `exit 1` and timeouts allow the tool call). Starting in Claude Code `v2.1.295` (satisfied by installed `v2.1.346`), `"onFailure": "block"` on `command` and `http` hooks fails closed on `exit 1`, crashes, missing scripts, invalid JSON, and timeouts. Older Claude Code versions (`< 2.1.295`) do not enforce `onFailure`.
- **Decision:** In P2, set `"onFailure": "block"` (with defensive `exit 2` traps) on release-guard hooks and run a live `PreToolUse` exit-1/timeout check, while continuing to rely on capability removal as the primary boundary (treating the Claude Code hook as defense-in-depth / best-effort).

## S5 Revocation

- **Date:** 2026-12-13
- **Question:** Does rotating a node's password + `refreshTokenKey()` on `POST /api/cote/node/revoke` immediately invalidate pre-existing node JWTs?
- **Method:** Tested in `TestRevokedNodeRejected` and `TestRevokedNodeRejectedOnEvent` using the exact JWT obtained before revoking the node.
- **Result:** Verified on PocketBase `v0.43.1` that rotating the node's password (`node.setPassword(...)`) + `node.refreshTokenKey()` inside `POST /api/cote/node/revoke` **immediately invalidates pre-existing JWTs** (in PocketBase `core/record_model.go`, changing password automatically rotates `tokenKey`, invalidating the JWT signing key immediately; `refreshTokenKey()` is also called explicitly for defense-in-depth):
  - `GET /api/cote/me` → `401`
  - `POST /api/cote/event` → `401`
  - `POST /api/collections/nodes/auth-refresh` → `401`
  - `GET /api/collections/projects/records` → `0` items; `GET /api/collections/projects/records/<id>` → `404`
  - Re-auth via `POST /api/collections/nodes/auth-with-password` with old password → `400`
- **Decision:** Keep password rotation + `refreshTokenKey()` + `revoked = true` in `POST /api/cote/node/revoke` (zero TTL window gap).

## S6 Fly edge header

- **Date:** 2026-12-13
- **Question:** Does Fly.io's proxy always set `Fly-Forwarded-Port` on public edge traffic and omit it on `fly proxy` (WireGuard) traffic, so `admin_guard.pb.js` blocks `/_/` and superuser APIs from the public internet?
- **Method:** Verified locally via `TestAdminBlockedFromEdge` (`server/itest/admin_guard_test.go`) covering `/_/`, `/api/collections/_superusers/...`, `/api/collections/<_superusers-id>/...` (`pbc_3142635823`), `/api/settings`, `/api/backups`, `/api/logs`, and `/api/crons` with and without `Fly-Forwarded-Port: 443`. Live Fly edge verification is queued with Task 12 Step 5 (staging deploy).
- **Result:** Locally, all admin UI and superuser/admin API paths return `403` when `Fly-Forwarded-Port` is present and remain reachable (`200`) over direct loopback without the header.
- **Decision:** Confirm on live Fly staging during Task 12 Step 5 (`curl https://<staging>.fly.dev/_/` → `403` and `fly proxy 8090:8080` → `200`). Fallback if Fly edge behavior ever differs: bind admin endpoints to an internal-only port not exposed in `fly.toml`'s `[http_service]`.

## Plan deviations

- **Task 2 (`docker build`):** Local `docker build -f server/Dockerfile -t agentcote-server:test .` was deferred because the Docker daemon is not running on the dev machine. The Go static Linux cross-compile (`CGO_ENABLED=0 GOOS=linux go build -trimpath`) succeeded locally; `docker build` should be verified once Docker is running or in CI.
- **Task 3 (`settings_sync.pb.js` hook):** PocketBase `v0.43.1` excludes `OnServe` from JSVM (`plugins/jsvm/binds.go`). `server/pb_hooks/settings_sync.pb.js` uses `onBootstrap((e) => { e.next(); ... })` instead, which runs after DB/migrations/settings initialization.
- **Task 3 (`nodes` collection rules):** `createRule`, `updateRule`, and `deleteRule` on `nodes` are set to `null` (superuser and `/api/cote/*` hooks only) rather than owner-writable, matching the enrollment/revocation hook design.
- **Task 5 (`TestRevokedNodeRejected`):** Exercised `GET /api/cote/me`, `POST /api/collections/nodes/auth-refresh`, `projects` list/view, and password re-auth until `POST /api/cote/event` landed in Task 8 (now also covered by `TestRevokedNodeRejectedOnEvent`).
- **Task 12 (Step 5 live Fly deploy):** Deferred until explicit user go-ahead (no `fly` commands executed during automated build).
