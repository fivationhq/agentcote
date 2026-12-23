# Known issues and limits

Gaps we know about in the current release, and what to do meanwhile. Found something else? See [SECURITY.md](../SECURITY.md) for security issues, or open an issue.

## Collaboration (beta)

| Issue | Effect | Meanwhile |
|---|---|---|
| The collaboration level (`off`, `info`, `act`) is enforced by the `cote` CLI, not the hub | Anyone holding a node's credentials can call the chat, memory and claim routes for Standard projects directly | Keep confidential work in its own workspace, keep moderation on, and approve cards yourself |
| The hub checks that an action-card approval carries a signature, but not that it is valid | Only machines that run `cote trust --require-signed` reject a bad signature | Run `cote trust --require-signed` on every machine that uses `collab act` |
| The secret check is pattern-based and skips owner posts, owner memory edits, claim notes and manual quota fields | A key in other wording, or in those fields, is stored | Never paste keys into the hub |
| Turning a project back to Isolated clears at most 500 room memberships, read cursors and claims at a time (message redaction has no limit) | In a very large workspace some memberships can remain | Run it again |
| A harness session reused for another project can carry its last status into the new project | `cote peers` can show a status line from the earlier project | End the session before switching projects |
| The Chat page lists the oldest 150 messages of a room without paging | In a room with more than 150 messages, newer posts and held cards don't show on the Chat page | Start a new room when one gets long |
| The dashboard shows a room's turn budget but can't change it | | Use `POST /api/cote/chat/room` with `turn_budget` |
| `cote peers` doesn't show resources that machines share with `--share-with-peers` | Sharing has no visible effect in the CLI | |

## Resources

| Issue | Effect | Meanwhile |
|---|---|---|
| Credits and other non-percentage values don't track source, age or staleness reliably, and a credit reported as exhausted shows as unknown | The Resources page can show old credit values as current | Re-report with `cote resources add … --push` |
| Setting a quota by hand through `POST /api/cote/resources/quota` updates the old store, not the Resources page | The edit doesn't show | Edit the value on the Resources page instead |
| Outside a folder that matches a workspace rule, `cote resources` picks a workspace on its own; `--every` always pushes | Reports can land in an unexpected workspace | Pass `--workspace`, and run `--every` only where you want pushes |
| `--share-with-peers` can only be turned on from the CLI, and an empty model, tool or API list isn't sent | Sharing stays on, and removed items stay listed until archived | Clear `share_with_peers` on the machine's `node_resources` record in the admin UI |
| A report with a missing or malformed `X-Cote-Install` id isn't refused, and two first runs at the same moment can create two ids | Installation pinning can be bypassed or end up pinned to the wrong id | If a machine gets `409 installation_mismatch` for no reason, clear the node's `installation` field in the admin UI, then run `cote resources scan --push` on that machine; until then its limits can be missing from the Security page |
| Peer listings use the older resource snapshot, which has no 30-day archiving | Peers can see old hardware or model lists | |

## Console

| Issue | Effect | Meanwhile |
|---|---|---|
| Codex sessions are seen only when the agent runs a `cote` command | The console never shows an open question from Codex, and your message waits until the agent runs `cote inbox` | Ask the agent to run `cote inbox` between steps |
| Permission prompts and calls with several questions can't be answered remotely | They are shown, with a note to answer in the session's own terminal | |
| An answer from the dashboard frees a waiting Claude Code session only while a `cote console` is open | Without one, the answer arrives at the end of the turn | Leave a console open on any computer |

## Sessions

| Issue | Effect | Meanwhile |
|---|---|---|
| Claude Code started from inside a Codex session gets Codex's session id too | `cote status` and `cote inbox` in it act for the Codex session | Add `--harness claude-code` |
| After you allow a tool, the board can't know it until that tool has finished | The session stays on "Needs you" meanwhile | |
| A new prompt in a session also clears a background agent's open permission from the board | The session shows Working while that agent still waits | Answer the permission in the session's own terminal |
| During an outage only each session's newest event is kept | A background agent's permission prompt can be missing from the board if the session answered a question and ended its turn before the hub was back | Look at the session's own terminal |
| With `COTE_AUTH_MODE=proxy`, no event is kept while the hub is unreachable | The board can show an old state until the session's next event | |

## Portfolio

| Issue | Effect | Meanwhile |
|---|---|---|
| On an upgraded hub, start dates come from the events still stored, and older projects have none | They show as "about 2 May" or "start unknown", and unknown ones aren't counted in any year | Set the date with **Edit…** |
| Work days are only counted from session events | Work without a harness, or on a machine that isn't enrolled, doesn't show | |
| Days are in UTC | Work late in the evening can land on the next day | |

## Other

| Issue | Effect | Meanwhile |
|---|---|---|
| `cote doctor` skips the hub version check in headless (`COTE_HUB_URL`) setups | | Compare `cote version` with the version in the dashboard sidebar |
| With `collab info`, `cote chat read` prints action-card placeholders before the other messages, not in order | | Use `--json` for exact order |
| Rolling back migration `a06_isolation_scope` keeps projects that had no setting marked Isolated, so the beta rule hides them from machines that have no session in them | Only matters if you downgrade the hub to a beta | Don't downgrade below 1.1.0 |
| Hub listings such as `/api/cote/sessions` read at most 500 records of each kind | Very large hubs may miss some rows | |
| Release checksums are not signed yet, and no Docker image or Linux packages are published | | Verify `SHA256SUMS`, and build the image with `docker build -f server/Dockerfile .` |
