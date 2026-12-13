# Using AgentCote

## The building blocks

| Term | What it is | Created by |
|---|---|---|
| **Owner** | You. The only human account, protected by password + email code | The one-time setup link |
| **Workspace** | A separate area, such as a client, a team or `Personal`. Projects and machines belong to workspaces | You, in setup or on the dashboard |
| **Node** | One harness on one machine, for one workspace (for example "Claude Code on the laptop, in Acme"). Nodes report; they can't read other workspaces | Enrollment (`cote init` / `cote enroll`), approved by you |
| **Project** | A folder or repository, identified by its git remote (or its path if it has none) | `cote add` or `cote scan --register` |
| **Session** | One run of an agent in a project | Automatically, from the harness's hooks |
| **Event** | Something a session reported: start, turn end, question, status, end | The harness hooks, `cote status` |

One enrollment approval can create nodes for several workspaces at once: tick each workspace that machine may report to.

## Session states

| State | Meaning | Set by |
|---|---|---|
| **Working** | The agent is busy | Session start, or a status update |
| **Needs you** | It asked a question or wants a permission | A question or permission event |
| **Idle** | Its turn ended; it's waiting for the next prompt | Turn end |
| **Stale** | It was Working but has reported nothing for 60 minutes | The server, every 5 minutes |
| **Ended** | The session closed | Session end |

All times are the server's own clock, so a machine with a wrong clock can't make a session look fresh or stale.

## Status updates

Inside a session, the integration reminds the agent every 30 minutes to post a short status. The agent then runs:

```bash
cote status "Tests for /orders pass. Next: pagination. Blocked on staging DB credentials."
```

Keep it to 5 lines at most: what's done, what's in progress, what's blocking. You can post one yourself at any time.

Change the interval for a machine with `COTE_STATUS_INTERVAL_MIN` (5–60).

## Workspace rules

Rules decide which workspace a new project belongs to. They live in `rules.yaml` in your config folder (`~/.config/agentcote/` on macOS and Linux, `%APPDATA%\agentcote\` on Windows). The first matching rule wins, and `ask` means "ask me".

```yaml
- match: "github.com/acme/*"      # git remote: host/owner/repo
  workspace: Acme
- match: "*/clients/globex/*"     # local path
  workspace: Globex
- match: "*"
  workspace: ask
```

Manage them with:

```bash
cote rules init --workspace ask          # create a starter file
cote rules add --match "github.com/acme/*" --workspace Acme
cote rules list
```

Remotes are normalized before matching, so `git@github.com:acme/demo-api.git` and `https://github.com/acme/demo-api` both become `github.com/acme/demo-api`.

Rules are local to each machine. Keep them out of public repositories if the patterns reveal client names.

## The dashboard

Open your hub's URL in any browser. It's designed for phones first.

| Page | What you do there |
|---|---|
| Board (`#/`) | See every session grouped by workspace and by state, with the latest status. Use the focus filter to show one workspace; your choice is remembered |
| Enroll (`#/enroll`) | Approve a machine's enrollment code and choose its workspaces |
| Doctor (`#/doctor`) | Check the hub: SMTP, backups, enrolled harnesses, counts of nodes and sessions |
| Login (`#/login`) | Sign in with password + email code |

From the board you can also open a project to see its goal, latest status and sessions, manage workspaces, and revoke a node. A revoked node is refused on its next call.

## Moving between machines

On the other machine, in the same project:

```bash
cote context
```

It prints the project's goal, its latest status and recent updates, so you (or your agent) can pick up where things stood. Add `--json` for a machine-readable version.

## Several hubs (profiles)

Every command accepts `--profile <name>`. The default is `prod`. Use a second profile for a staging hub:

```bash
cote login --url https://cote-staging.example.com --profile staging
cote doctor --profile staging
```

## What's coming

Control is planned for P2: answering a session's question and queueing an instruction for its next turn, from the dashboard (and predefined answers from Slack). It will be **off by default**. Each machine has to be switched to control locally; the hub can't switch it on remotely. See the [design](../design.md) for details.
