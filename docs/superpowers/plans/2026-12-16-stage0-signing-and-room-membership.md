# Stage 0: Signed Approvals and Explicit Room Membership Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Fix two live beta security bugs: the dashboard approves action cards without signing them, and
pruning a session silently widens access to session-specific rooms.

**Architecture:**
- The signing fix moves payload construction into a pure, tested helper in `dashboard/board.js`. The
  helper uses the already-loaded module key (not the un-awaited async loader) and fails visibly when
  the hub requires signing but the browser can't sign.
- The server binds the signed `seq` to the `seq` it actually assigns.
- Room membership gets an explicit `member_kind`, so an empty session can never mean "any session" for a
  session member.

**Tech Stack:** PocketBase 0.43.1 JS hooks (Goja), Go 1.x integration tests (`server/itest`), vanilla ES
modules with `node --test` + linkedom (`dashboard/`).

**Spec:** `docs/superpowers/specs/2026-12-16-resource-hub-and-collab-ux-design.md` §6.4 (the existing
approval bug) and §5.2 (`room_members`). Migration numbering differs from the spec: this stage takes
`a04`, so the resource hub migration becomes `a05`.

## Global Constraints

- Repository fixtures only: workspaces `Acme`, `Globex`, `Initech`, `Personal`; projects `demo-*`; `example.com` (AGENTS.md).
- All new or changed collection rules stay `OWNER_RULE` (RFC §3.3).
- Migrations are forward-only.
- `dashboard/` and `server/pb_public/` must stay byte-identical; copy after every dashboard change.
- No em dashes in new user-facing copy. Use British spelling in docs.
- Commit after each task. No attribution lines in commit messages.

## Review Focus

1. **An approval is made while another message is being published, so `last_seq` moves.** The server
   must refuse a signature that is bound to a stale seq (409 `seq_changed`). The dashboard reloads and
   the owner approves again. (Task 2.)
2. **The browser holds a key for a different `key_id` than the hub's (the key was rotated).** Signing
   must count as impossible and approval must fail visibly, not be sent unsigned. (Task 1.)
3. **The owner has never set up signing (`enabled:false`).** Approval proceeds unsigned exactly as
   today, so instances that don't use signing keep working. (Task 1.)
4. **Existing `room_members` rows created before the migration.** They are backfilled correctly: a row
   with a session becomes `session`, a row without one becomes `project`. (Task 3.)
5. **A project member with harness `any`.** It still grants access to every session of that project
   after the change. (Task 3.)

---

### Task 1: Dashboard builds signed moderation payloads, or refuses

**Files:**
- Modify: `dashboard/board.js` (add an exported helper)
- Modify: `dashboard/app.js:6788-6806` (use the helper)
- Test: `dashboard/board.test.js`
- Copy: `dashboard/{board,app}.js` → `server/pb_public/`

**Interfaces:**
- Produces: `export async function buildModerationPayload({ messageId, decision, msg, room, signing, sign })`
  - `signing` is `{ enabled: boolean, hubKeyId: string, localKey: { seedB64, keyId } | null }`
  - `sign` is a function with the same shape as `signRoomApproval` from `crypto.js`
  - Returns `{ message_id, decision, seq?, ...sigFields }`
  - Throws `Error('signing_required')` when `decision === 'approve'`, `msg.kind` is one of
    `handoff | review | action`, `signing.enabled` is true, and the local key is missing or its
    `keyId` differs from `hubKeyId` (compared case-insensitively)
  - When signing, it signs `seq = Number(room.last_seq || 0) + 1` and includes that `seq` in the payload

- [ ] **Step 1: Write the failing tests** in `dashboard/board.test.js`:
  - `buildModerationPayload signs action approvals with the loaded key`
    - Setup: `signing = { enabled: true, hubKeyId: 'ABCD', localKey: { seedB64: 'S', keyId: 'abcd' } }`,
      `room.last_seq = 4`, `msg = { kind: 'action', body: 'Run tests' }`, and a stub `sign` that records
      its args and returns `{ sig_version: 'cote-room-sig-v1', signature: 'X' }`
    - Assert: `sign` was called with `seq: 5`, `purpose: 'action-approve'`, `body: 'Run tests'`
    - Assert: the payload includes `seq: 5`, `signature: 'X'` and `decision: 'approve'`
  - `buildModerationPayload refuses when signing is enabled but no matching key`
    - Run it twice, with `localKey: null` and with `keyId: 'OTHER'`
    - Assert: both reject with message `signing_required`, and `sign` is never called
  - `buildModerationPayload sends unsigned when signing is disabled or not an action`
    - Case 1: `enabled: false` with an action, which gives no `signature` and no `seq`
    - Case 2: `kind: 'note'`, which is not signed
    - Case 3: `decision: 'reject'`, which is not signed

- [ ] **Step 2: Run them and confirm they fail**
  Run: `cd dashboard && node --test`
  Expected: FAIL, because `buildModerationPayload` is not exported

- [ ] **Step 3: Implement `buildModerationPayload` in `dashboard/board.js`**

- [ ] **Step 4: Wire it into `app.js`**
  In the `onModerate` handler, call the helper with
  `signing = { enabled: hubSigningInfo.enabled, hubKeyId: hubSigningInfo.key_id, localKey: localSigningKey }`
  and `sign = signRoomApproval`. On `signing_required`, show:
  `showAlert(msgBox, 'error', 'Unlock your signing key on this device (Account → Signing) to approve action cards. Nothing was sent.')`
  Remove the un-awaited `loadLocalSigningKey()` call.

- [ ] **Step 5: Run the tests and confirm they pass**
  Run: `cd dashboard && node --test`
  Expected: all pass (34 existing plus 3 new)

- [ ] **Step 6: Copy the files and commit**
  ```bash
  cp dashboard/board.js dashboard/app.js server/pb_public/
  git add dashboard/board.js dashboard/app.js dashboard/board.test.js server/pb_public/board.js server/pb_public/app.js
  git commit -m "fix(dashboard): sign action-card approvals with the loaded key, refuse when signing is required but unavailable"
  ```

### Task 2: Server binds the signed seq to the published seq

**Files:**
- Modify: `server/pb_hooks/collab.pb.js:1013-1037` (moderate route, approve branch)
- Test: `server/itest/collab_test.go` (new test)

**Interfaces:**
- Consumes: the payload `seq` from Task 1
- Produces: `POST /api/cote/chat/moderate` returns 409 `{error:"seq_changed", expected_seq:N}`
  when `signature` is present and `body.seq !== room.last_seq + 1`. Nothing changes: the room seq,
  the turn count and the message status all stay as they were.

- [ ] **Step 1: Write the failing test `TestModerateRejectsSignatureForStaleSeq`**
  - Setup: create an Acme workspace room with an action card pending. Publish one other message first,
    so that `last_seq` moves from 0 to 1.
  - Act: approve, with `sig_version: "cote-room-sig-v1"`, `signature: "x"` and `seq: 1`.
  - Assert: status 409, `error == "seq_changed"`, `expected_seq == 2`. The message status is still
    `pending`, and `rooms.last_seq` is still 1.
  - Also assert: approving without a signature still returns 200, so unsigned instances are unchanged.

- [ ] **Step 2: Run the test and confirm it fails**
  Run: `cd server && go test ./itest/ -run TestModerateRejectsSignatureForStaleSeq -count=1`
  Expected: FAIL (it returns 200 today)

- [ ] **Step 3: Implement**
  Inside the transaction, before `txApp.save(room)`, return 409 when a signature is present and
  `parseInt(body.seq) !== nextSeq`.

- [ ] **Step 4: Run the collab tests and confirm they pass**
  Run: `cd server && go test ./itest/ -run 'Collab|Moderate' -count=1`
  Expected: PASS

- [ ] **Step 5: Handle the 409 in the dashboard**
  In `app.js` `onModerate`, on `seq_changed`, call `await loadChat(activeRoom.id)` and show
  `'The room moved on while you were approving. Review and approve again.'`. Then copy the file
  to `pb_public`.

- [ ] **Step 6: Commit**
  ```bash
  git add server/pb_hooks/collab.pb.js server/itest/collab_test.go dashboard/app.js server/pb_public/app.js
  git commit -m "fix(collab): refuse signed approvals bound to a stale seq"
  ```

### Task 3: Explicit room membership kind

**Files:**
- Create: `server/pb_migrations/a04_room_member_kind.js`
- Modify: `server/pb_hooks/lib/collab.js:109-135` (`canAccessRoom`)
- Modify: `server/pb_hooks/collab.pb.js:782-792` and `:859-895` (set `member_kind` on create)
- Test: `server/itest/collab_test.go`

**Interfaces:**
- Produces:
  - `room_members.member_kind` is a select with values `project | session`, required
  - `room_members.session` gets `cascadeDelete: true`
  - `canAccessRoom` returns true for a `session` member only when `ms !== "" && ms === sess.id`
  - Project members behave as they do today (harness `any` or a matching harness)

- [ ] **Step 1: Write the failing test `TestSessionMemberPruneDoesNotWidenAccess`**
  - Setup: in Acme, a standard project `demo-api` with two sessions, S1 and S2, on the same node. Create
    a group room whose member is session S1 only.
  - Act: delete S1 through the superuser API, which is what node pruning does.
  - Assert: S2 gets 403 or `room_not_found` from `GET /api/cote/chat/messages?room=<id>`.
  - Also assert: a project-kind member with harness `any` still lets S2 read the room.

- [ ] **Step 2: Run the test and confirm it fails**
  Run: `cd server && go test ./itest/ -run TestSessionMemberPruneDoesNotWidenAccess -count=1`
  Expected: FAIL. Today S2 gets 200, because the cleared session matches every session.

- [ ] **Step 3: Write migration `a04_room_member_kind.js`**
  - Add `member_kind` (select, required, values `["project","session"]`)
  - Set `session.cascadeDelete = true`
  - Backfill: rows with a non-empty `session` get `session`, the rest get `project`
  - The down function removes the field and restores `cascadeDelete: false`

- [ ] **Step 4: Update `canAccessRoom` and both creation sites** to set and check `member_kind`

- [ ] **Step 5: Run the full server suite**
  Run: `cd server && go test ./... -count=1`
  Expected: PASS. The known TOTP timing flake can be rerun once.

- [ ] **Step 6: Commit**
  ```bash
  git add server/pb_migrations/a04_room_member_kind.js server/pb_hooks/lib/collab.js server/pb_hooks/collab.pb.js server/itest/collab_test.go
  git commit -m "fix(collab): explicit room member kind so pruned sessions cannot widen room access"
  ```

### Task 4: Restore rehearsal for the new migration

**Files:** none new; uses `scripts/test-restore-rehearsal.sh`

- [ ] **Step 1: Run the rehearsal**
  Run: `bash scripts/test-restore-rehearsal.sh`
  Expected: exit 0, with migrations through `a04_room_member_kind` applied to a restored v1.0.x-shaped backup

- [ ] **Step 2: Record it.** Add a line under `## [Unreleased]` in `CHANGELOG.md`:
  - Fixed: dashboard approvals of action cards are signed when signing is enabled, and refused when they cannot be signed.
  - Fixed: removing a session no longer widens access to rooms that listed that session.

  Commit with `docs: changelog for stage 0 fixes`.
