# Project History (Portfolio) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A Portfolio page that shows what happened to every project started in a year, with state, reason, dates and work days that survive retention and deletion.

**Architecture:** Four new owner-only collections sit above `projects`, which doesn't change. One `onRecordCreate` hook on `projects` gives every new repo a portfolio project, whichever route created it. `lib/portfolio.js` holds all the logic, and the routes in `portfolio.pb.js` stay thin. Nodes get one write-only route.

**Tech Stack:** PocketBase 0.43.1 JS hooks (Goja), Go integration tests, Go CLI, vanilla ES modules tested with `node --test` and linkedom.

**Spec:** `docs/superpowers/specs/2026-12-19-project-history-design.md`

**Checked before planning** with throwaway hubs:
- `onRecordCreate(fn, "projects")` fires for `/api/cote/project`, `/api/cote/event` and the collection API. Writes made through `e.app` roll back with the surrounding transaction.
- The `id` column has a random default, so `INSERT … SELECT` works in a migration.
- `superuser upsert` doesn't run the app's migrations; `serve` does.

## Global Constraints

- Fixtures only: `Acme`, `Globex`, `Initech`, `Personal`, `demo-*`, `workstation-a`, `example.com`.
- States: `active`, `paused`, `dropped`, `done`, `hidden`. Reasons: `too_hard`, `too_expensive`, `waiting`, `no_demand`, `no_time`, `replaced`, `other`. `paused` and `dropped` need a reason; the other states store none.
- Work events: `turn.end`, `status`, `question`, `permission.request`. Nothing else counts as work.
- Quiet after 30 days. "Continue" waits 30 more. "Revive?" needs work more than 24 hours after the state was set or the question dismissed.
- Notes are at most 500 characters, titles 200. Days are UTC `YYYY-MM-DD`.
- `util.hasSecretPattern()` runs on every title and note from a request; a match returns 400 `secret_rejected`.
- New collections: list and view use `@request.auth.collectionName = "users"`; create, update and delete rules are `null`.
- Audit details hold ids and states only, never titles or notes.
- `dashboard/` and `server/pb_public/` stay byte-identical. No `innerHTML`. No em dashes in UI copy.
- A 1.1.1 CLI keeps working. No existing response loses or renames a field.
- Conventional Commits with `git commit -s`. No attribution lines. No push, deploy or tag.

## Review Focus

1. **A proposal is replaced while the owner is reading it.** Confirm must refuse it, not apply text the owner never saw. (Task 3)
2. **Two joined repos worked on the same day.** That is one work day, not two. (Task 2)
3. **A workspace or project is renamed.** The page shows the new name; a deleted one keeps its last name. (Tasks 2 and 5)
4. **A split or delete leaves an active project with no repo on the hub.** It becomes `dropped`, so it can't ask forever. (Tasks 4 and 5)
5. **A project was registered but never worked on.** It becomes quiet 30 days after it was created, and the page says "no recorded work". (Task 2)

## File Structure

| File | Responsibility |
|---|---|
| `server/pb_migrations/a07_portfolio.js` | Create collections, fill them for existing hubs |
| `server/pb_hooks/lib/portfolio.js` | All portfolio logic |
| `server/pb_hooks/portfolio.pb.js` | Create hook and the seven routes |
| `server/pb_hooks/ingest.pb.js` | One call to record work; `keep_history` in both delete routes |
| `server/pb_hooks/status.pb.js` | Export |
| `server/itest/portfolio_test.go` | Server tests |
| `cli/internal/cmd/outcome.go`, `cli/internal/coteclient/portfolio.go` | `cote outcome` |
| `dashboard/portfolio.js`, `dashboard/portfolio.test.js` | Pure rendering and its tests |
| `dashboard/app.js`, `board.js`, `index.html`, `style.css`, `sw.js` | Route, navigation, dialogs |

---

### Task 1: Collections, upgrade, and recording work

**Files:**
- Create: `server/pb_migrations/a07_portfolio.js`, `server/pb_hooks/lib/portfolio.js`, `server/pb_hooks/portfolio.pb.js`, `server/itest/portfolio_test.go`
- Modify: `server/pb_hooks/ingest.pb.js` (event route, after the event record is saved), `server/itest/harness_test.go:285`, `server/itest/rules_test.go:517`

**Interfaces:**
- Produces, in `lib/portfolio.js`:
  - `attachProject(app, projectRec)`: does nothing if a source with that workspace and key exists. Otherwise creates a `portfolio` (state `active`, `state_at` now), a source (`started_on` today, not estimated) and a `started` log entry from `hub`.
  - `recordWork(app, workspaceID, key, evType)`: ignores types that aren't work; sets `last_work_at`; adds today's `work_days` row if missing.
- Produces, in the test package: `startHubAt(t, dataDir, migrationsDir string, extraEnv map[string]string) *Hub`. `startHubWithEnv` becomes a call to it.

Collections, exactly:

| Name | Fields | Unique index |
|---|---|---|
| `portfolio` | `workspace_id`, `workspace_name`, `title`, `state` select, `state_at` date, `reason` select, `note`, `started_on`, `ask_after` date, `proposal` json | |
| `portfolio_sources` | `item` relation (cascade), `workspace_id`, `key`, `title`, `started_on`, `started_estimated` bool, `last_work_at` date | `(workspace_id, key)` |
| `portfolio_log` | `item` relation (cascade), `type` select, `reason`, `note`, `source` select, `at` date | |
| `work_days` | `source` relation (cascade), `day` | `(source, day)` |

`portfolio.title` is empty until the owner sets it or a join or delete fixes it. While it is empty the project's own title is shown, so renames follow. `portfolio_sources.title` holds the last known title once a repo is deleted.

- [ ] **Step 1: Write the failing tests**
  - `TestPortfolioCreatedForEveryNewProject`: create projects through `/api/cote/project`, `/api/cote/event` and the collection API. Each has exactly one source, item and `started` log entry.
  - `TestWorkDaysCountOnlyWork`: send `session.start`, `heartbeat`, `error` and `session.end`: no `work_days` and an empty `last_work_at`. Then send `status` twice: one row for today.
  - `TestPortfolioUpgrade`: start a hub with a copy of `pb_migrations` without `a07`. Seed through the superuser: `demo-api` with `status` events at `2026-11-02` and `2026-11-05` and a heartbeat at `2026-11-09`; `demo-old`, archived, with a session whose `last_event_at` is `2026-06-01` and no events; `demo-empty` with nothing. Stop it, then start on the same data with every migration. Expect:

    | Project | `started_on` | Estimated | Work days | `last_work_at` | `state_at` |
    |---|---|---|---|---|---|
    | `demo-api` | `2026-11-02` | true | 2 | 2026-11-05 | 2026-11-05 |
    | `demo-old` | empty | false | 0 | 2026-06-01 | 2026-06-01 |
    | `demo-empty` | empty | false | 0 | empty | empty |

  - Add the four collections to the list in `rules_test.go`: owner reads, nobody else does, and no one writes.
- [ ] **Step 2: Run them.** `cd server && go test ./itest -run 'Portfolio|WorkDays|Rules' -count=1`. Expected: FAIL, missing collections.
- [ ] **Step 3: Write the migration.** It can't load hook files, so it must stand alone. Fill the tables in SQL. Work days: `INSERT INTO work_days (source, day) SELECT DISTINCT` from `events` joined to `sessions`, `projects` and `portfolio_sources`, filtered to the four work types, using `substr(at, 1, 10)`. The down migration deletes the four collections.
- [ ] **Step 4: Write `attachProject`, `recordWork` and the hook.** The hook calls `e.next()` first, then `attachProject(e.app, e.record)`. Call `recordWork(txApp, …)` inside the event route's transaction.
- [ ] **Step 5: Run the same command, then all of `go test ./...`.** Expected: PASS.
- [ ] **Step 6: Commit** `feat(hub): keep a portfolio record and work days for every project`

### Task 2: Reading the portfolio

**Files:** Modify `lib/portfolio.js`, `portfolio.pb.js`, `status.pb.js` (export), `portfolio_test.go`

**Interfaces:**
- Produces: `buildPortfolio(app, year, now) -> object`, where `year` is `""` or `"2026"`, and `GET /api/cote/portfolio?year=` (owner only; 400 `invalid_year`):

```
{ year, years: ["2026"], counts: {started, done, active, quiet, paused, dropped},
  unknown_start, needs_answer: [Item + ask], stopped: [Item], projects: [Item] }
Item = { id, title, workspace_id, workspace, state, state_at, reason, note,
  started_on, started_estimated, work_days, first_day, last_day, last_work_at,
  quiet_days, proposal, repos: [{key, title, project_id, archived, deleted}], log: [...] }
ask = "quiet" | "archived" | "revive" | "proposal"
```

Rules the code must follow:

- **Title:** `portfolio.title`, else the title of the repo that started first, else the last part of its key.
- **Workspace name:** the live name, else the stored copy.
- **Start:** `portfolio.started_on` if set, else the earliest known start of its sources.
- **Quiet:** `active`, and the later of `last_work_at` and `state_at` is empty or 30 or more days ago.
- **Asks,** in this order, one per project; never for `hidden` or for an entry with no repo on the hub:
  1. `proposal`, when one is open.
  2. `quiet`, then `archived` (all repos archived), both only when `ask_after` is empty or past.
  3. `revive`, for `paused` or `dropped`, when `last_work_at` is later than both `state_at + 24h` and `ask_after`.
- **Counts:** only projects that started in the year, or all known starts without a year. `active` leaves out quiet ones, so the five states add up to `started`. `unknown_start` is always the full number.
- **Lists:** `projects` follows the year; without a year it also has the unknown starts. `needs_answer` and `stopped` (paused and dropped, newest first) ignore the year. Hidden projects appear only in `projects`.
- **Work days** per project: `COUNT(DISTINCT day)` across its sources.

- [ ] **Step 1: Write the failing tests.** Seed dates through the superuser.
  - `TestPortfolioCountsAddUp`: projects started this year that are active with recent work, active but quiet, paused, dropped, done and hidden, plus one with an unknown start and one from last year. For this year: `started` 5, `unknown_start` 1, and the other five numbers are 1 each. Take the year from the clock, so the test still passes next year.
  - `TestPortfolioAsks`: a table of state, dates and archived flags against the expected `ask`. Include work 23 and 25 hours after a drop, and a project created 31 days ago and never worked on (`quiet`).
  - `TestPortfolioSharedDayCountsOnce`: two sources of one item with the same day give `work_days` 1.
  - `TestPortfolioFollowsRenames`: rename the project and the workspace; both new names show.
  - `TestPortfolioIsOwnerOnly`: node 401 or 403, anonymous 401.
  - `TestPortfolioSurvivesRetention`: run the cron with events past retention and prune a revoked node. The response is unchanged.
  - Extend the export test: `portfolio`, `portfolio_sources`, `portfolio_log` and `work_days` are present and complete.
- [ ] **Step 2: Run** `go test ./itest -run 'Portfolio|Export' -count=1`. Expected: FAIL with 404.
- [ ] **Step 3: Implement.** Load the collections once and group them in memory.
- [ ] **Step 4: Run again, then `go test ./...`.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(hub): report project history by year`

### Task 3: Changing a state, and proposals from sessions

**Files:** Modify `lib/portfolio.js`, `portfolio.pb.js`, `portfolio_test.go`

**Interfaces:**
- Produces:
  - `setState(txApp, item, {state, reason, note, source})`: saves, sets `state_at`, clears `ask_after` and `proposal`, writes a log entry (`revived` for `active`). Reviving also unarchives its repos.
  - `POST /api/cote/portfolio/state` (owner): `{id, action: "set", state, reason?, note?}`, `{id, action: "continue"}`, `{id, action: "confirm", proposal_at, reason?, note?}` or `{id, action: "dismiss"}`.
  - `POST /api/cote/portfolio/edit` (owner): `{id, title?, started_on?, note?}`. An empty `started_on` or `title` goes back to the automatic value.
  - `POST /api/cote/portfolio/propose` (node): `{project_key, state, reason?, note?}` returns `{ok: true}` and nothing else.

| Case | Response |
|---|---|
| Unknown id, or unknown key for this node | 404 `not_found` / `project_not_found` |
| Bad state or reason | 400 `invalid_state` / `invalid_reason` |
| Pausing or dropping without a reason, including on confirm | 400 `reason_required` |
| `active` with no repo on the hub | 409 `no_repo` |
| `proposal_at` isn't the open proposal's `at` | 409 `proposal_changed` |
| Start date malformed or in the future | 400 `invalid_date` |
| Empty title with no repo on the hub | 400 `title_required` |

"Continue" sets `ask_after` to 30 days from now. "Dismiss" removes the open proposal; without one it sets `ask_after` to 24 hours from now. A proposal accepts only `paused`, `dropped` and `done`, records the machine name, and replaces an earlier one.

- [ ] **Step 1: Write the failing tests**
  - `TestPortfolioStateChanges`: pause, drop, done, hide and revive each write one log entry with source `owner`. Reviving unarchives the repo, and its next event is accepted.
  - `TestPortfolioStateRejects`: one case per row of the table above.
  - `TestProposalNeedsOwner`: after `propose` the state is unchanged and the ask is `proposal`. Confirm applies it with log source `session`.
  - `TestProposalReplacedBeforeConfirm`: propose twice, confirm with the first `proposal_at`: 409 and no change.
  - `TestProposalStaysInWorkspace`: a Globex node can't propose for an Acme key (404), and the response for its own key has only `ok`.
  - `TestPortfolioRejectsSecrets`: a secret-shaped note or title gives 400 `secret_rejected` on all three routes.
  - `TestContinueAndDismiss`: the question goes away, and comes back after `ask_after` passes.
- [ ] **Step 2: Run** `go test ./itest -run 'Portfolio|Proposal|Continue' -count=1`. Expected: FAIL with 404.
- [ ] **Step 3: Implement.** Each route reads and writes in one transaction and writes an audit entry: `portfolio.state`, `portfolio.edit` or `portfolio.propose`.
- [ ] **Step 4: Run again, then `go test ./...`.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(hub): record why projects stop, with proposals from sessions`

### Task 4: Join and split

**Files:** Modify `lib/portfolio.js`, `portfolio.pb.js`, `portfolio_test.go`

**Interfaces:**
- Consumes: `setState` from Task 3.
- Produces:
  - `POST /api/cote/portfolio/join` `{into, from}`. 400 `same_project`, 409 `different_workspace`.
  - `POST /api/cote/portfolio/split` `{id, key}` returns the new `id`. 409 `only_repo`.
  - `settle(txApp, item)`: if the item is `active` and has no repo on the hub, `setState` to `dropped`, reason `other`, source `hub`.

Join fixes `into.title` to the title shown, moves sources and log entries, deletes `from` and logs `joined`. If only `from` has an owner's start date, `into.started_on` becomes the earlier of that date and `into`'s own start. Split copies state, `state_at` and reason but not the note, logs `split` on both, then runs `settle` on both.

- [ ] **Step 1: Write the failing tests**
  - `TestJoinThenSplitRestoresRepos`: each repo's start date and work days are the same afterwards.
  - `TestJoinKeepsFirst`: title and state come from `into`; the start is the earlier of the two.
  - `TestJoinAcrossWorkspacesRefused`: 409 and nothing changes.
  - `TestJoinDoesNotOpenAccess`: with a room and a claim in `demo-web`, a session in `demo-api` gets the same responses before and after the join from `chat`, `peers`, `claims` and `memory`. The node's view of both `projects` rows is also unchanged.
  - `TestSplitLeavesNoActiveEntryWithoutRepo`.
- [ ] **Step 2: Run** `go test ./itest -run 'Join|Split' -count=1`. Expected: FAIL with 404.
- [ ] **Step 3: Implement,** then run again and run `go test ./...`. Expected: PASS.
- [ ] **Step 4: Commit** `feat(hub): group several repos as one project`

### Task 5: Deleting

**Files:** Modify `lib/portfolio.js`, `portfolio.pb.js`, `ingest.pb.js` (`project/delete`, `workspace/delete`), `portfolio_test.go`

**Interfaces:**
- Consumes: `settle`.
- Produces:
  - `projectDeleted(txApp, workspaceID, key, title, keep)`, called after the project row is deleted, in the same transaction.
  - `workspaceDeleted(txApp, workspaceID, name, keep)`.
  - Optional `keep_history: true` on both delete routes. Anything else erases.
  - `POST /api/cote/portfolio/erase` `{id}`; 409 `has_repo`.

| | Keep | Erase |
|---|---|---|
| Other repos on the hub remain | Save the source's title; the source stays | Delete the source and its work days |
| It was the last one on the hub | Save titles and the workspace name, then `settle` | Delete the whole entry |

Erasing a workspace removes every entry with that `workspace_id`, including ones without a repo. A title that matches the secret patterns is saved as the last part of the key.

- [ ] **Step 1: Write the failing tests**
  - `TestDeleteErasesByDefault`: a body without `keep_history`, as 1.1.1 sends, leaves no row in the four collections that mentions the project.
  - `TestDeleteKeepsHistory`: the entry is `dropped`, reason `other`, with its title and work days. A `done` project stays `done`.
  - `TestDeleteOneOfTwo`: the other repo's work days, the log and the title stay.
  - `TestDeleteWorkspaceHistory`: kept entries show the old workspace name; erasing also removes earlier kept entries.
  - `TestReturningRepoIsCountedOnce`: delete with keep, then send an event for the same key: one source, one item, `started` still 1.
  - `TestEraseOnlyWithoutRepo`.
- [ ] **Step 2: Run** `go test ./itest -run 'Delete|Returning|Erase' -count=1`. Expected: FAIL.
- [ ] **Step 3: Implement,** then run again and run `go test ./...`. Expected: PASS.
- [ ] **Step 4: Commit** `feat(hub): keep or erase history when a project is deleted`

### Task 6: `cote outcome`

**Files:**
- Create: `cli/internal/cmd/outcome.go`, `cli/internal/cmd/outcome_test.go`, `cli/internal/coteclient/portfolio.go`
- Modify: `cli/cmd/cote/main.go` (dispatch and root help), `cli/internal/cmd/completion.go`, the five `project-ops/SKILL.md` copies, `docs/reference/cli.md`, `README.md` command table

**Interfaces:**
- Produces:
  - `func (c *Client) ProposeOutcome(token, projectKey, state, reason, note string) error`, and `var ErrOutcomeUnsupported`, returned for a 404 whose body has no `project_not_found`.
  - `func RunOutcome(args []string, stdout, stderr io.Writer) int` for `cote outcome paused|dropped|done [--reason R] [--note "…"] [--harness H] [--profile P]`, with flags accepted before or after the state (`parseFlagsAnywhere`).

Workspace, harness, headless and token-retry handling follow `RunStatus`. Copy:
- Success: `Suggested: <state>. The owner confirms it on the Portfolio page.`
- Older hub: `error: this hub is too old for cote outcome: upgrade it first`, exit 1.
- Project not on the hub: `error: this project is not on the hub yet: run cote add first`, exit 1.
- Bad state or reason: exit 2, listing the allowed values, with no request sent.

The skill text, the same in all copies: run `cote outcome` only when the user says the work is finished, paused or abandoned; never infer it from silence or from finishing one task; it only suggests, and the owner confirms.

- [ ] **Step 1: Write the failing tests** against an `httptest` server: the request body, each of the four messages with its exit code, and flags after the state.
- [ ] **Step 2: Run** `cd cli && go test ./internal/cmd -run Outcome -count=1`. Expected: FAIL to compile.
- [ ] **Step 3: Implement,** update the skill copies, then run `go test ./...`. Expected: PASS, including `TestSkillCopiesMatch`.
- [ ] **Step 4: Commit** `feat(cli): suggest a project outcome with cote outcome`

### Task 7: The Portfolio page

**Files:**
- Create: `dashboard/portfolio.js`, `dashboard/portfolio.test.js`
- Modify: `dashboard/app.js`, `board.js` (`NAV_SECTIONS`, `resolveNavSection`), `index.html`, `style.css`, `sw.js` (add `./portfolio.js`, cache `v12`), `.github/workflows/ci.yml:106` (add `portfolio.js` to the compared files), and the `server/pb_public/` copies

**Interfaces:**
- Consumes: the `GET` response from Task 2 and the routes from Tasks 3 to 5.
- Produces, in `portfolio.js`; each takes `doc` first, as the helpers in `board.js` do:
  - `REASONS` (value and label pairs), `stateLine(item)`, `askLine(item)`
  - `renderCounts(doc, data)`, `renderAsk(doc, item, on)`, `renderStopped(doc, item, on)`, `renderProject(doc, item, on)`
  - `filterProjects(items, {q, state, workspace})`

Behaviour the spec leaves open:
- Sidebar item below Board, keyboard `g` then `p`, and a Board link reading `Portfolio (3 need an answer)`. If that request fails, the Board shows a plain `Portfolio` link and still loads.
- "Needs an answer" shows five, then a "Show all" button.
- Pause, Drop and confirming a proposal without a reason open one dialog with a required reason select and an optional note.
- A row opens to show its repos, log, "Split off", "Edit" and, for entries without a repo, "Erase".
- "Join two" turns on checkboxes. The dialog names both projects, says which title and state stay, and says that chat and permissions don't change.
- On 409 `proposal_changed` the page reloads the list and says the suggestion changed.
- Reviving shows: `If you ran cote remove for this repo, delete its ignore rule on that machine.`

- [ ] **Step 1: Write the failing tests**
  - Counts render six numbers plus "Start unknown: 6 older projects", and leave that line out at 0.
  - `askLine` for each of the four asks, including "no recorded work".
  - A title and note containing `<img onerror>` end up as text.
  - Hidden projects show only when the state filter is "Hidden".
  - A kept entry has Erase and no Revive.
  - `resolveNavSection('/portfolio')` is `portfolio`.
- [ ] **Step 2: Run** `node --test dashboard/*.test.js`. Expected: FAIL, module missing.
- [ ] **Step 3: Implement,** copy the files to `server/pb_public/`, and run again. Expected: PASS, and no `innerHTML`.
- [ ] **Step 4: Check it in a browser** on a local hub with fixtures, at desktop width and 375 px, light and dark: answer a question, join, split, revive. The console stays clean.
- [ ] **Step 5: Commit** `feat(dashboard): add the Portfolio page`

### Task 8: Delete dialogs and documentation

**Files:**
- Modify: `dashboard/app.js` (project delete about line 4140, workspace delete about line 4593) and its copy, `dashboard/portfolio.js`, `portfolio.test.js`, `docs/guide/using.md`, `docs/guide/security.md`, `docs/reference/api.md`, `docs/design.md`, `docs/known-issues.md`, `CHANGELOG.md`

**Interfaces:**
- Produces: `keepHistoryField(doc) -> {node, checked()}` in `portfolio.js`, used by both dialogs.

Copy: the checkbox reads `Keep a history entry (title, dates, outcome)`, ticked by default, with the hint `Untick to erase its history too. Active projects are recorded as dropped.` The project button changes from "Confirm delete & wipe history" to "Confirm delete", because it no longer always wipes.

- [ ] **Step 1: Write the failing test:** the field is ticked by default, and `checked()` follows it.
- [ ] **Step 2: Implement.** Send `keep_history` from both dialogs. Run `node --test dashboard/*.test.js`. Expected: PASS.
- [ ] **Step 3: Update the docs.** `using.md`: the page, joining, outcomes. `security.md`: what is kept after retention and deletion, and how to erase it. `api.md`: seven routes and `keep_history`. `design.md`: the four collections. `known-issues.md`: start dates on upgraded hubs are estimated or unknown. `CHANGELOG.md`: an Unreleased entry, including the one-time review list after upgrading.
- [ ] **Step 4: Run everything:** `(cd server && go test ./...)`, `(cd cli && go test ./...)`, `node --test dashboard/*.test.js`, `scripts/check-private-terms.sh`. Expected: PASS.
- [ ] **Step 5: Try an old CLI.** Build `cote` from tag `v1.1.1` in a scratch folder and run `add`, `status` and `remove` against the new hub. All three succeed.
- [ ] **Step 6: Commit** `feat(dashboard): choose whether deleting keeps history`
