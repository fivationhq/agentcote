# AgentCote — Test Plan

*Applies to all phases. P0 integration, CLI, and dashboard tests live in `server/itest/`, `cli/internal/`, and `dashboard/`; later phases add theirs here.*

## 1. Principles

| Principle | Meaning in practice |
|---|---|
| **Tests are the security spec** | Every access rule, route check and guard has a test that fails if it is loosened. Changing such a test needs the same review as changing the rule |
| **Real PocketBase, no mocks for rules** | Server tests start the pinned PocketBase binary (`startHub`) with the real migrations and hooks. Rule behaviour is never simulated |
| **Test first** | Each plan task follows: write the failing test → see it fail → implement → see it pass → commit |
| **The agent session is sacred** | No test may pass if the hub can block, slow (> 3 s) or break a harness session |
| **Fictitious data only** | Fixtures use the workspaces `Acme`, `Globex`, `Initech` and `Personal`, the projects `demo-*`, and `example.com` emails. Never real names, orgs, paths or machines |
| **Same tests guard upgrades** | A PocketBase or harness upgrade is accepted only if the full suite passes on the new version |

## 2. Test levels

| Level | Scope | Tooling | Where | Runs |
|---|---|---|---|---|
| **Unit** | CLI packages (config, rules, project key, secrets, hook mapping); dashboard pure logic (`board.js`) | `go test`; `node --test` | `cli/internal/**`, `dashboard/*.test.js` | Every commit (CI) |
| **Integration** | Collections, rules, routes, cron and admin guard on a real PocketBase | `go test` with the `startHub` harness | `server/itest/` | Every commit (CI) |
| **Contract** | Hook payloads from each harness → `cote emit` mapping | Recorded JSON fixtures per harness *version* | `cli/internal/<harness>/testdata/<version>/` | Every commit; fixtures are refreshed whenever a harness updates |
| **End-to-end (local)** | Local hub + CLI + a real harness session in a scratch repo | Scripted checklist (§6); automated with headless harness modes where possible (`claude -p`, `codex exec`, `agy --print`) | `e2e/` | Before each phase exit |
| **Deployment** | Fly staging: health, setup link, login with MFA, enrollment, live session | `docs/deploy-fly.md` checklist + `scripts/smoke.sh <url>` | Staging | Every deploy |
| **Backup / restore** | Restore the latest backup into a temp instance and check data | `scripts/restore-rehearsal.sh` | Local or CI | Every upgrade; monthly |
| **Privacy** | No secrets or private terms in tracked files, staged diffs, or promoted commits | gitleaks + `check-private-terms.sh` | Pre-commit, CI, promotion workflow | Every commit and every promotion |
| **Release** | Installer checksum enforcement; fresh-machine quickstart | `scripts/test-install.sh`; timed manual run | CI; manual at P5 | Every tag; P5 |

## 3. Security test suite (authorization regression)

Run as `go test ./server/itest -run Sec`. It must pass before every deploy and every PocketBase upgrade.

### 3.1 Rule matrix (table-driven)

One test iterates **actor × collection × operation** and asserts the expected outcome. The actors are:

| Actor | Who it is |
|---|---|
| `anon` | No login |
| `owner` | The `users` account, MFA satisfied |
| `owner-no-mfa` | `users` with a password but no OTP |
| `node-A1` | A node in workspace A |
| `node-A2` | A second node in workspace A |
| `node-B1` | A node in workspace B |
| `node-revoked` | A revoked node |

The collections are `users`, `workspaces`, `nodes`, `projects`, `sessions`, `events`, `requests`, `enrollments` and `setup_tokens`, plus `messages` from P2. The operations are list, view, create, update and delete.

Expected outcomes, in short:
- **Owner** (MFA satisfied): full access to every collection, except `enrollments` and `setup_tokens`, which are hooks-only.
- **`owner-no-mfa`**: cannot obtain a token at all.
- **Any node**: no create, update or delete on any collection. It can view or list only its own workspace's `workspaces` and `projects` rows, and only its own `sessions`, `events` and `requests`.
- **`node-revoked`**: rejected by every `/api/cote/*` route. Until its token's TTL runs out, it can only view or list its own records.
- **`anon`**: no access anywhere.

### 3.2 Targeted abuse tests

| Area | Test | Phase |
|---|---|---|
| Sign-up | Anonymous user creation is rejected | P0 |
| MFA | A password-only login can't access data; OTP completes login | P0 |
| Setup link | Single use; refused once an owner exists; refused without SMTP; only the hash is stored | P0 |
| Enrollment | Wrong poll secret; expired code; 5 bad codes lock it; credentials returned exactly once; approve requires the owner | P0 |
| Cross-workspace | A node can't read, create or modify another workspace's projects or sessions, even with a guessed project key | P0 |
| Self-escalation | A node can't change its own `workspace` or `revoked`, or its session's node | P0 |
| Revocation | A revoked node is rejected on its next route call; its SSE stream doesn't deliver new data after revocation (spike S2 → test in P2) | P0/P2 |
| Admin exposure | `/_/` and the superuser API are 403 from the public edge on Fly | P0 |
| XSS | Titles, statuses and questions containing HTML/JS render as text in every dashboard view | P0 |
| Payload limits | > 4 KB payloads are truncated and flagged; control characters are stored without breaking JSON | P0 |
| Messages (control) | Nodes can't create messages; Slack can create only non-executing kinds; executing kinds require an MFA dashboard session | P2 |
| Decision binding | A decision whose `op_digest` or `request_id` mismatches is dropped and audited | P2 |
| Remote approval | `off`: remote Allow is impossible. `trusted`: needs the local `--i-accept-risk` flag and shows a banner | P2 |
| Release guard | Guarded commands fail closed when the hub is unreachable, times out, or the decision is missing | P1 |
| Capability removal | `cote doctor` detects a token with public-repo write, admin or package scope, uncapped paid keys, and SSH keys with public-repo write; control can't be enabled while it reports blockers | P1 |

## 4. Failure injection (reliability)

| Condition | Expected | Phase |
|---|---|---|
| Hub down (closed port) | `cote emit` exits 0 in < 3 s; the error is logged locally; the session is unaffected | P0 |
| Hub slow (10 s response) | Same as above (2 s client timeout) | P0 |
| Hub returns 500 or malformed JSON | Same; no stdout output | P0 |
| Expired or invalid node token | Re-authenticates once; on failure, logs and exits 0 | P0 |
| Clock skew of ±5 h on the client | Ordering and staleness unaffected (server time only) | P0 |
| Corrupted backup | `restore-rehearsal.sh` exits non-zero | P0 |
| Crash between lease and inject | The message returns to `queued` after lease expiry; no double run (dedup by ID) | P2 |
| Crash between inject and ack | The message is marked **ambiguous** and shown on the dashboard; never silently redelivered | P2 |
| Two consumers (Stop hook + listener) lease at once | Exactly one gets the lease | P2 |
| Stale consumer acks after its lease expired | The ack is rejected (lease generation mismatch) | P2 |
| Nine queued instructions | Delivered as one batched continuation (respects Claude Code's 8-continuation cap) | P2 |
| `stop` queued behind instructions | `stop` is delivered first | P2 |
| SSE idle disconnect (5 min) | The listener reconnects; no message is lost (lease is the source of truth) | P2 |
| `asyncRewake` poller dies | The dashboard shows "turn-end only"; the next turn end re-arms it | P2 |
| Machine offline for a day | Events from before are lost (best effort, by design); the session shows **stale** | P0 |

## 5. Harness capability tests (P3)

For each harness and version, keep a **capability manifest** (`adapters/<harness>/capabilities.yaml`) and verify it with contract fixtures plus one e2e run:

| Capability | Claude Code | Codex | Antigravity | OpenCode | Cowork |
|---|---|---|---|---|---|
| Events reported | e2e | e2e | e2e | e2e | spike |
| Question captured | AskUserQuestion fixture | fixture | fixture | fixture | spike |
| Turn-end inject (P2) | e2e | e2e | e2e | e2e | n/a (monitor only) |
| Remote permission (P2, opt-in) | e2e | e2e | e2e (30 s timeout case) | e2e | n/a |
| Zero-token wake | e2e (asyncRewake) | n/a | n/a | e2e (plugin) | n/a |
| Hook timeout never blocks the session | e2e | e2e | e2e | e2e | spike |
| Local model (Ollama/vLLM) | e2e (best effort) | e2e | n/a | e2e | n/a |

## 6. Manual acceptance checklists (phase exits)

### P0 exit (stories S1, S3, S4, O1, O2, O4–O6, M1, M2, M4, M5, G4, X1, X2)

| # | Step | Expected |
|---|---|---|
| 1 | Deploy staging; open the setup link from `fly logs` | Owner account is created; OTP email arrives; the link no longer works |
| 2 | Log in on a phone (375 px) | Board loads; tap targets are usable |
| 3 | Create workspaces Acme and Personal | Tabs appear |
| 4 | Install the CLI via `install.sh` on two machines (macOS + Linux arm64) | `cote --version` works; a tampered checksum is refused |
| 5 | `cote add` in a repo matching the Acme rule | Enrollment code shown → approve on the phone with Acme and Personal ticked → hooks installed → project card in Acme |
| 6 | Second project in Personal on the same machine | No new code; card appears in Personal |
| 7 | Run a Claude Code session; trigger AskUserQuestion | Card moves Working → Needs you (question shown) → Idle after answering locally |
| 8 | Work for longer than the status interval (set it to 5 min for the test) | Reminder appears in the session; ≤ 5-line status shows on the card |
| 9 | Stop the hub; keep working in Claude Code | No delay or error in the session; errors logged locally |
| 10 | Leave a session silent for longer than `COTE_STALE_MIN` (set it low) | Card shows **Stale** |
| 11 | Revoke one node in the dashboard | Its next event is rejected; the card stops updating |
| 12 | Open `/_/` via the public URL, then via `fly proxy` | 403, then the admin login |
| 13 | Run `restore-rehearsal.sh` on the latest staging backup | Exit 0 |
| 14 | Focus filter on Acme; reload | Filter persists |

Later phases (P1–P5) add their own checklists to this section when their plans are written.

## 7. Traceability (P0)

| Story | Automated tests |
|---|---|
| S1 setup | `TestSetupCreatesOwnerOnce`, `TestSetupRequiresSMTP`, `TestPublicSignupBlocked` |
| S4 install | `test-install.sh` |
| O1/O2 add + enroll | `TestEnrollHappyPath`, `TestEnrollCredentialsOnlyOnce`, `TestAddAsksWhenRuleSaysAsk` |
| O4 workspace rules | `TestRulesFirstMatchWins`, `TestRulesAsk`, `TestProjectKey*` |
| O6 revoke | `TestRevokedNodeRejected` |
| M1/M4 board | `board.test.js` (grouping, focus, text-only render) |
| M2 status | `TestReminderFixedText`, `TestEventStateMachine` |
| M5 monitor default | `TestConfigRejectsControlModeInP0`, `TestMapNoStdoutExceptReminder` |
| G4 no cross-instruct | Rule matrix, `TestNodeCannotCreateAnything` |
| X1 backups | `test-restore-rehearsal.sh` |
| X2 upgrades | Full `server/itest` suite on staging before promotion |

## 8. Environments and CI

| Environment | Purpose | Data |
|---|---|---|
| Local (`startHub`) | Unit, integration, e2e | Ephemeral temp dirs |
| CI (GitHub Actions) | `ubuntu-24.04` + `ubuntu-24.04-arm` + `macos-14` for the CLI; Linux for the server | Ephemeral |
| Staging (Fly) | Deploy smoke, P-exit checklists, upgrade rehearsal | Test projects only |
| Prod (Fly or local Mac) | Real use; **smoke only** (`/api/health`), never destructive tests | Real |

**CI gates (required to merge):** unit + integration + privacy + build. **Deploy gate:** security suite + smoke on staging.
