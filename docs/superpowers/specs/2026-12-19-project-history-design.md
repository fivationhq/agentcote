# Project history (Portfolio): design

- **Status:** approved by the owner on 2026-12-19. Nothing is built yet.
- **Scope:** the first step of project management in AgentCote. Usage and cost, a resume brief, and optional phases come later, each with its own design.

## Why

The owner runs many projects across repos, machines and harnesses, and wants to answer: *what happened to everything I started this year, and which stopped projects are worth reviving?*

The hub can't answer that today:

- It doesn't store when a project started.
- A project is one repo or folder, so a product in three repos counts as three projects.
- Nothing records that a project was paused, dropped or finished, or why.
- Events are deleted after `COTE_RETENTION_DAYS` (default 90). Pruning a revoked node deletes its ended sessions.

## Goals

1. Show every project started in a year, with its current state, on one page.
2. Record when a project is paused, dropped, finished or revived, and why.
3. Let several repos and folders count as one project.
4. Let sessions do the updating where possible. The owner confirms anything that changes a project's state.
5. Keep this history when events, sessions and machines are removed.

## Non-goals

- Tokens, cost, models, phases, versions, tasks, lessons learned, client reports.
- A score or prediction for which project to revive.
- Pulling data from GitHub or any other service.
- Joining projects across workspaces.
- Push notifications about quiet projects.

**It has failed if** it feels like paperwork, if a state changes without the owner knowing, or if joining repos lets one repo's session see another's chat, claims or memory.

## Approaches

| | A. Fields on `projects` | B. A portfolio layer above `projects` (chosen) | C. Merge repos into one `projects` row |
|---|---|---|---|
| How | Add state, reason and dates to each repo's row | New records that each own one or more repos or folders | One row owns several repo keys; sessions move |
| Good | Smallest change | Chat, claims, isolation and control keep working per repo; survives deletion | Every feature sees one project |
| Bad | Can't group repos; history is lost on delete | One extra layer to explain | Room access, claims and isolation hang off `projects`, so joining could expose private chat; hard to undo |

B was picked after an independent review showed the access problem with C.

## How it works

```
Portfolio project "Booking app"        state, reason, dates, log
 ├─ github.com/acme/demo-api            existing project row: sessions,
 ├─ github.com/acme/demo-web            chat, claims, isolation unchanged
 └─ path:/work/demo-proposal
```

Every repo or folder gets a portfolio project of its own automatically. The owner joins them where they belong together.

### States

| State | Meaning | Set by |
|---|---|---|
| `active` | The default | Hub, or owner (revive) |
| `paused` | Stopped, meant to continue | Owner, or a confirmed proposal |
| `dropped` | Abandoned | Owner, or a confirmed proposal |
| `done` | Finished | Owner, or a confirmed proposal |
| `hidden` | Not a real project, such as a folder opened once. Left out of all counts | Owner |

Pausing and dropping need a reason: `too_hard`, `too_expensive`, `waiting`, `no_demand`, `no_time`, `replaced` or `other`. A note (up to 500 characters) is optional.

### "Needs an answer"

The page lists a project here when one of these is true. They are worked out when the page loads, not stored.

| Condition | Question |
|---|---|
| `active`, and no work for 30 days | Continue, pause, drop, done or hide? |
| `active`, and all its repos are archived | Same |
| `paused` or `dropped`, with work more than 24 hours after the state was set or the question was dismissed | Revive? |
| A session has proposed a state | Confirm or dismiss? |

"Continue" asks again after 30 more days. Entries without a repo on the hub are never listed here. The Board shows only a count that links to the page.

### What counts as work

A day counts as a work day for a repo when the hub accepts a `turn.end`, `status`, `question` or `permission.request` event for it. Opening a session, heartbeats, errors and session ends don't count. Days are in UTC. The hub also keeps the time of each repo's last work, because `last_event_at` on sessions moves with heartbeats.

### Proposals from sessions

```bash
cote outcome paused|dropped|done [--reason <reason>] [--note "…"]
```

- It applies to the project of the current folder and sends a proposal. It never changes the state itself.
- A portfolio project has at most one open proposal. A newer one replaces it.
- The `project-ops` skill tells agents to run it when the user says that work is finished, paused or abandoned, and not to guess.
- On a hub older than this feature it says that the hub needs upgrading and exits 1.

### Join, split, revive

- **Join:** pick two portfolio projects in the same workspace; the first one picked keeps its title and state. Repos and log entries move to it, and the other record is removed.
- **Split:** take one repo out. It gets its own portfolio project with the same state. Its start date and work days go with it. Older log entries, and a start date the owner typed in, stay where they are.
- **Start date:** the owner's own date if there is one, otherwise the earliest known start among its repos. So it stays right after a join or a split.
- **Revive:** sets `active` and unarchives its archived repos, because the hub ignores events for archived ones. The page reminds the owner that a local `ignore` rule from `cote remove` must be removed on that machine.

None of these touch sessions, rooms, claims, memory or isolation.

### Deleting

Deleting a project or workspace today erases everything, and the docs say so. The confirmation gets a checkbox, **"Keep a history entry (title, repo, dates, outcome, notes)"**, ticked by default. An API call that leaves the option out erases, as today.

| | Box ticked | Box unticked |
|---|---|---|
| The only repo in its portfolio project | The entry stays. If it was `active`, it is recorded as `dropped`, reason `other`; the dialog says so | The whole entry is erased, with its log |
| One of several repos, including ones deleted earlier with their history kept | Nothing changes except that the repo is marked as deleted | That repo, its start date, its work days, its suggestion, and its title if the entry showed it, are erased. The log and notes stay, because they describe the joined project |

A kept entry without a repo can be edited, given another state or erased, but not revived. If the same repo reports again in the same workspace, the hub attaches it to the kept entry instead of creating a second one, and the "Revive?" question follows.

## Data (migration `a07`)

All four collections are owner-only to read. Only hub routes write to them.

| Collection | Fields |
|---|---|
| `portfolio` | `workspace_id` and `workspace_name` (text copies, so an entry outlives its workspace), `title` (empty while it follows the repo's own title), `state`, `state_at`, `reason`, `note`, `started_on` (only if the owner set it), `ask_after`, `proposal` (JSON: state, reason, note, machine, at) |
| `portfolio_sources` | `item` (relation, cascade), `workspace_id`, `key` (the repo or folder), `title` (the last known one, kept when the repo is deleted), `started_on` (empty if unknown), `started_estimated`, `last_work_at`; unique on `workspace_id` and `key` |
| `portfolio_log` | `item` (relation, cascade), `type` (`started`, `paused`, `dropped`, `done`, `revived`, `hidden`, `joined`, `split`), `reason`, `note`, `source` (`owner`, `session`, `hub`), `at` |
| `work_days` | `source` (relation, cascade), `day` (`YYYY-MM-DD`); unique on both |

A source matches a `projects` row by workspace and key. `projects` itself doesn't change: machines can read every project row in their workspace, so a link there would show them which repos are joined.

- **Retention:** `COTE_RETENTION_DAYS` doesn't apply to these collections. At one row per repo per work day they stay small.
- **Creating entries:** `POST /api/cote/project` and `POST /api/cote/event` both create projects today. Both use one shared helper that also creates the portfolio project.
- **Existing hubs:** the migration creates one portfolio project per existing project, including archived ones. Work days come from stored events. The start is the first of those days, marked estimated. With no stored events the start is **unknown**, and the last work is taken from the latest `last_event_at` of its sessions, so old projects show up as quiet. A session that moved between repos counts for its latest repo, because the hub only stores that.
- **First visit after upgrading:** old, quiet and archived projects all appear under "Needs an answer". That is intended: it is the owner's one-time review of what was abandoned. The list shows five at a time.

## API

| Route | Who | Does |
|---|---|---|
| `GET /api/cote/portfolio?year=` | owner | Projects, what needs an answer, and the year's counts. Without `year`, all years |
| `POST /api/cote/portfolio/state` | owner | Set a state with reason and note; "continue"; confirm or dismiss a proposal |
| `POST /api/cote/portfolio/edit` | owner | Title, start date, note |
| `POST /api/cote/portfolio/join`, `/split`, `/erase` | owner | As above; `erase` is only for entries without a repo |
| `POST /api/cote/portfolio/propose` | node | Propose a state for one project key in the node's own workspace. Returns only `ok` |

`project/delete` and `workspace/delete` accept an optional `keep_history`. The owner's JSON export includes the new collections.

## The page

`#/portfolio`, in the sidebar below Board. On a phone it is reached from a link on the Board.

```
Portfolio                                             Year [2026 ▾]
Started 14   Done 5   Active 4   Quiet 2   Paused 1   Dropped 2
Start unknown: 6 older projects

Needs an answer (2)
  Demo site · Acme · quiet for 41 days
     [Continue] [Pause…] [Drop…] [Done] [Hide]
  Report tool · Globex · a session proposes: done "Sent to client"
     [Confirm] [Dismiss]

Stopped projects
  Photo sorter · Personal · dropped 3 May · too hard
     Feb – May · 11 work days · "Model lost track of albums"   [Revive]

All projects   [Search] [State ▾] [Workspace ▾]        [Join two…]
  Booking app · Acme · active · since 12 Jan · 38 work days · 3 repos
```

**Counting:** "Started" counts projects whose start date falls in the year. The other numbers split that same group by its state today, so they add up to "Started". Quiet means active with no work for 30 days. Projects with an unknown start are shown as a separate number until the owner sets a date. Hidden projects are never counted.

**Year picker:** it filters the counts and "All projects", and has an "All years" choice. "Needs an answer" and "Stopped projects" always cover every year, because that is where old projects are found.

## Security and privacy

- Titles, reasons and notes can come from a session, so they are untrusted: shown as text only, length-limited, and refused if they match the hub's secret patterns.
- A node can propose only for a project in its own workspace, and can't read the portfolio. It learns nothing about other repos in the same portfolio project.
- `security.md` gets a row saying what is kept, and that it stays until the owner erases it.

## Done when

1. A hub upgraded from 1.1.1 shows every existing project once, with work days from its stored events.
2. Pruning events and revoked nodes changes nothing on the page.
3. After joining two repos, a session in one still can't read the other's rooms or claims, and no machine can see that they are joined.
4. Join followed by split restores each repo's work days and start date.
5. A proposal doesn't change the state until the owner confirms it, and a proposal for another workspace is refused.
6. Heartbeats alone never make a quiet project look active.
7. Deleting a project's only repo with the box unticked leaves nothing about it in the new collections. Deleting one of several leaves the other repos' history intact.
8. A repo that returns after a kept delete is counted once.
9. A 1.1.1 CLI keeps working against the new hub.

## Left to the builder

File layout, exact wording and styling within the existing dashboard, error codes in the style of the existing routes, and how the work is split into commits.
