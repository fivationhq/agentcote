# Spikes and Verification Log

## S0 Pin

- **Date:** 2026-12-13
- **Module path:** `ganigeorgiev.com/pocketbase/pocketbase`
- **Version:** `v0.43.1`
- **SumDB lookup (`https://sum.golang.org/lookup/ganigeorgiev.com/pocketbase/pocketbase@v0.43.1`):**
  - Entry `73129517`
  - `ganigeorgiev.com/pocketbase/pocketbase v0.43.1 h1:1KyNR6/Q3gtlFKROkkjfTUDqlolrv/I+C7iYifepvSo=`
  - `ganigeorgiev.com/pocketbase/pocketbase v0.43.1/go.mod h1:6oK8go6yPwYaz0zaOfepxMgA4KdUVl79TaPOCviuMGc=`
- **Verification:** `go mod download` and `go mod verify` passed cleanly against the Go checksum database.

## S1 Rules

- **Date:** 2026-12-13
- **`@request.auth.collectionName` (`TestCollectionNameRule`):** Verified PASS on PocketBase `v0.43.1`. A valid `nodes` auth token attempting to create a `workspaces` record (guarded by `@request.auth.collectionName = "users"`) is rejected with HTTP `400` (`Failed to create record.`) and no record is written; listing `users` returns `0` items.
- **`@request.auth.revoked` & full rule matrix (`TestSecRuleMatrix`):** Verified PASS across all 272 subtests (`anon`, `owner`, `owner-no-mfa`, `node-A1`, `node-A2`, `node-B1`, `node-revoked` × all 9 P0 collections × list/view/create/update/delete):
  - `owner-no-mfa` receives HTTP `401` with `mfaId` and no token; OTP via SMTP completes MFA login.
  - `node-revoked` is blocked from re-authenticating (`authRule = "revoked = false"`) and its pre-revocation token sees `0` items on `list` and is denied on `view`/`create`/`update`/`delete` via `@request.auth.revoked = false`.
  - No node can `create`, `update`, or `delete` any collection.
  - `enrollments` and `setup_tokens` return `403` for all non-superuser actors (including `owner`).

## Plan deviations

- **Task 2 (`docker build`):** Local `docker build -f server/Dockerfile -t agent-hub-server:test .` was deferred because the Docker daemon is not running on the dev machine. The Go static Linux cross-compile (`CGO_ENABLED=0 GOOS=linux go build -trimpath`) succeeded locally; `docker build` should be verified once Docker is running or in CI.
- **Task 3 (`settings_sync.pb.js` hook):** PocketBase `v0.43.1` excludes `OnServe` from JSVM (`plugins/jsvm/binds.go`). `server/pb_hooks/settings_sync.pb.js` uses `onBootstrap((e) => { e.next(); ... })` instead, which runs after DB/migrations/settings initialization.
- **Task 3 (`nodes` collection rules):** `createRule`, `updateRule`, and `deleteRule` on `nodes` are set to `null` (superuser and `/api/hub/*` hooks only) rather than owner-writable, matching the enrollment/revocation hook design.
