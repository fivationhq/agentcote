# Adding a harness

*Audience: contributors (people or agents) who want AgentCote to support another agent harness, such as OpenCode or a local-model setup.*

A harness integration has two parts:

1. **Reporting**: the harness's hooks or plugin events call `cote emit`.
2. **A skill**: instructions that tell the agent when to post a status and how to register projects.

The hub doesn't change. All harnesses use the same `/api/cote/event` contract.

## The contract

### Event types and their effect

| Event | Send when | Session becomes | Payload |
|---|---|---|---|
| `session.start` | A session starts or resumes | Working | none |
| `turn.end` | The agent finishes a turn and waits for input | Idle | none |
| `question` | The agent asks the user a question | Needs you | `{"text": "…", "options": ["…"]}` |
| `permission.request` | The harness asks permission for a tool | Needs you | `{"text": "<tool> <short input>"}` |
| `status` | The agent posts a status (via `cote status`) | Working | `{"text": "<≤5 lines>"}` |
| `session.end` | The session closes | Ended | none |
| `heartbeat` | Optional liveness signal | unchanged | none |
| `error` | Optional: the harness reports an error | unchanged | `{"text": "…"}` |

Each event needs a stable **harness session ID** (any string that is unique to the session) and the **project key**, which the CLI works out from the current folder.

### Calling `cote emit`

```bash
# Generic: works from any hook system that can run a command
cote emit --harness <name> --type turn.end --session-id "$SESSION_ID"
cote emit --harness <name> --type question --session-id "$SESSION_ID" \
  --payload-json '{"text":"Which data split?","options":["Held-out","Validation"]}'
```

For harnesses with structured hook JSON on stdin, add a mapper (like `cli/internal/claudecode/hookmap.go`) and call `cote emit --harness <name> --from-hook <HookEvent>`.

### Hard requirements

These are tested and non-negotiable:

| Requirement | Why |
|---|---|
| The hook command **always exits 0** | A failing hook must never interrupt the session |
| It completes in **under 3 seconds** with the hub down (2-second network timeout) | Reporting must never slow the agent |
| It writes **nothing to stdout**, except a fixed, locally generated reminder | Hook stdout can be read by the harness as instructions or decisions; P0 is monitor-only |
| It never returns block, continue, allow or deny decisions | Same reason. Control arrives in P2 behind a local opt-in |
| It never sends secrets or full tool input | Permission text is cut to 200 characters; payloads over 4 KB are truncated by the server |
| All HTTP goes through `cli/internal/coteclient` | One place to enforce timeouts and auth; no other CLI package imports `net/http` |

## Step by step

1. **Map the harness's events.** Fill in this table for the harness and put it in your pull request:

   | Harness hook or event | AgentCote event | Session ID source | Payload source |
   |---|---|---|---|
   | e.g. `session.idle` | `turn.end` | event field `session_id` | none |

2. **Record fixtures.** Capture real hook payloads from the harness version you target and save them under `cli/internal/<harness>/testdata/<version>/`. Use fictitious content only (`demo-*` projects, `example.com`).
3. **Write the mapper test first**: given each fixture, the expected `coteclient.Event`, and no stdout except the allowed reminder. Then implement the mapper in `cli/internal/<harness>/`.
4. **Add the integration files**: the plugin or hook config that calls `cote emit`, and a `skills/project-ops/SKILL.md` based on [skills/project-ops/SKILL.md](../../skills/project-ops/SKILL.md). Anything `cote` installs must be embedded in the binary (as `cli/internal/claudecode/plugin/` is), because release installs ship only the binary. Skill-only harnesses can keep their files under `adapters/<harness>/`.
5. **Teach the CLI to install it**: add the harness to `cli/internal/harness` so that `cote setup-harness --harness <name>` and `cote doctor` know about it.
6. **Prove it never blocks**: add a test that runs the hook path against a closed port and asserts exit 0 in under 3 seconds with empty stdout.
7. **Document it**: add a row to the harness tables in [using-agentcote.md](using-agentcote.md) and the README.

## Harnesses without hooks

If a harness has no hook system, ship only the skill. The agent then reports through `cote status` at the start of substantial work, when blocked, when done, and about every 30 minutes. The board still shows the session, but without automatic Idle and Needs-you transitions.

## Reference implementation

The Claude Code adapter is the complete example:

| File | Role |
|---|---|
| `cli/internal/claudecode/plugin/hooks/hooks.json` | Hooks that call `cote emit --from-hook <Event>` (5-second hook timeout) |
| `cli/internal/claudecode/hookmap.go` | Maps hook JSON to events; emits the fixed status reminder from `PostToolUse` |
| `cli/internal/claudecode/install.go` | Embeds the plugin in the binary, writes it to `<config dir>/claude-plugin/` and installs it through a local marketplace |
| `cli/internal/claudecode/plugin/skills/project-ops/SKILL.md` | The skill the agent reads |
