# `cote` CLI reference

```
cote [--version] <command> [flags] [args]
```

Every command that talks to the hub accepts `--profile <name>`. The profile picks which saved hub to use, and defaults to the one you set up first (`prod`). Every network call times out after 2 seconds.

| Command | Purpose |
|---|---|
| [`init`](#cote-init) | One-command setup: hub URL, starter rules, harness integration, enrollment |
| [`login`](#cote-login) | Save a hub URL for a profile |
| [`enroll`](#cote-enroll) | Enroll this machine and harness |
| [`setup-harness`](#cote-setup-harness) | Install the plugin or skill for a harness |
| [`rules`](#cote-rules) | Create, add and list workspace rules |
| [`doctor`](#cote-doctor) | Check readiness |
| [`add`](#cote-add) | Register the current project |
| [`scan`](#cote-scan) | Find git repos and optionally register them |
| [`projects`](#cote-projects) | List visible projects |
| [`context`](#cote-context) | Show the current project's summary and recent updates |
| [`status`](#cote-status) | Post a status update |
| [`emit`](#cote-emit) | Send a raw session event (used by hooks) |
| `version` | Print the version (same as `--version`) |

Harness names are `claude-code`, `codex` and `antigravity`.

## `cote init`

```bash
cote init --url <hub-url> [--harness claude-code] [--workspace ask] [--machine <name>] [--profile prod] [--skip-enroll]
```

Saves the hub URL in monitor-only mode, creates `rules.yaml` if missing (with `--workspace` as the catch-all), installs the harness integration, and starts enrollment. `--hub` is an alias for `--url`. `--machine` defaults to the hostname.

## `cote login`

```bash
cote login --url <hub-url> [--profile prod]
```

Stores only the URL. There is no password here: machines authenticate with credentials from enrollment.

## `cote enroll`

```bash
cote enroll --harness <name> [--machine <name>] [--profile <name>]
```

Prints an 8-character code and the approval link (`<hub>/#/enroll`), then waits. Approve on the dashboard, ticking the workspaces this machine may report to. Credentials are delivered once, then stored in the Keychain (macOS) or a private file.

## `cote setup-harness`

```bash
cote setup-harness --harness <claude-code|codex|antigravity|all>
```

| Harness | What gets installed |
|---|---|
| `claude-code` | The AgentCote plugin (hooks + `project-ops` skill), registered as a local plugin marketplace |
| `codex`, `antigravity` | The `project-ops` skill in `~/.agents/skills/project-ops` (override with `COTE_SKILLS_DIR`) |

## `cote rules`

```bash
cote rules init [--workspace ask] [--force]
cote rules add --match <glob> --workspace <name|ask>
cote rules list
```

Globs match the absolute project path or the normalized git remote (`host/owner/repo`). The first match wins. See [workspace rules](../guide/using.md#workspace-rules).

## `cote doctor`

```bash
cote doctor [--harness claude-code] [--profile <name>] [--json]
```

Runs the checks listed in [troubleshooting](../guide/troubleshooting.md#cote-doctor-checks). Exits non-zero if a required check fails.

## `cote add`

```bash
cote add --title <title> --goal <one sentence> --status <1–2 lines> [--harness claude-code] [--profile <name>]
```

Registers the current folder. The project key is the normalized git remote, or the path if there is none. The workspace comes from your rules. If the rule says `ask`, you are prompted in a terminal; in a script (no terminal) the command fails and asks you to add a rule.

## `cote scan`

```bash
cote scan [--depth 2] [--register] [--harness claude-code] [--profile <name>] [dir]
```

Finds git repositories under `dir` (default: the current folder) up to `--depth` levels deep, and shows the workspace each one would go to. `--register` registers them.

## `cote projects`

```bash
cote projects [--harness claude-code] [--profile <name>] [--json]
```

Lists the projects your enrolled nodes can see.

## `cote context`

```bash
cote context [--limit 5] [--harness claude-code] [--profile <name>] [--json]
```

Shows the current project's title, goal, status and the most recent `--limit` updates. Handy when you continue work on another machine.

## `cote status`

```bash
cote status "<up to 5 lines>" [--session-id <id>] [--harness claude-code] [--profile <name>]
```

Posts a status update and sets the session to **Working**. Without `--session-id`, it uses the last active session for this project.

## `cote emit`

```bash
cote emit --harness <name> (--from-hook <HookEvent> | --type <event-type>) [--session-id <id>] [--payload-json '<json>'] [--profile <name>]
```

Used by harness hooks; you rarely run it yourself. With `--from-hook`, it reads the hook's JSON from stdin and maps it (see [adding a harness](../agents/adding-a-harness.md)). It **always exits 0** and writes nothing to stdout, except the fixed status reminder for Claude Code's `PostToolUse`. Failures go to `emit-errors.log` in the state folder.

Event types: `session.start`, `turn.end`, `status`, `question`, `permission.request`, `error`, `session.end`, `heartbeat`.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Success (and always, for `emit`) |
| 1 | The command failed (message on stderr) |
| 2 | Usage error: unknown command or bad flags |
