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
| `help` | Print command usage and help (`--help`, `-h`) |
| `version` | Print the version (same as `--version`) |

Harness names are `claude-code`, `codex` and `antigravity`. When `--harness` is omitted on commands like `add`, `scan`, `projects`, `context`, `status`, or `doctor`, `cote` automatically selects your sole enrolled harness (or defaults to `claude-code` if none/multiple are enrolled).

## `cote init`

```bash
cote init --url <hub-url> [--harness claude-code] [--workspace ask] [--workspaces Acme,Personal] [--machine <name>] [--profile prod] [--skip-enroll]
```

Saves the hub URL in monitor-only mode, creates `rules.yaml` if missing (with `--workspace` as the catch-all), installs the harness integration, and starts enrollment. `--workspaces` passes comma-separated suggested workspace names into the `#/enroll` link so the dashboard can pre-select or create them on approval. `--hub` is an alias for `--url`. `--machine` defaults to the hostname.

## `cote login`

```bash
cote login --url <hub-url> [--profile prod]
```

Stores only the URL. There is no password here: machines authenticate with credentials from enrollment.

## `cote enroll`

```bash
cote enroll --harness <name> [--workspaces Acme,Personal] [--machine <name>] [--profile <name>]
```

Prints an 8-character code and the approval link (`<hub>/#/enroll`), then waits. Approve on the dashboard, ticking existing workspaces or creating new ones (`--workspaces` pre-populates suggestions in the link). Credentials are delivered once, then stored in the Keychain (macOS) or a private file.

## `cote setup-harness`

```bash
cote setup-harness --harness <claude-code|codex|antigravity|all> [--disable]
```

| Harness | What gets installed |
|---|---|
| `claude-code` | The AgentCote plugin (hooks + `project-ops` skill), registered as a local plugin marketplace. In already-open Claude Code sessions, run `/reload-plugins` (or restart) to activate hooks |
| `codex`, `antigravity` | The `project-ops` skill in `~/.agents/skills/project-ops` (override with `COTE_SKILLS_DIR`) |

Pass `--disable` to uninstall/disable the harness integration cleanly.

## `cote rules`

```bash
cote rules init [--workspace ask] [--force]
cote rules add --match <glob> --workspace <name|ask>
cote rules list
```

Globs match the absolute project path or the normalized git remote (`host/owner/repo`). The first match wins. See [workspace rules](../guide/using.md#workspace-rules).

## `cote doctor`

```bash
cote doctor [--harness <name>] [--profile <name>] [--smoke] [--json]
```

Runs the checks listed in [troubleshooting](../guide/troubleshooting.md#cote-doctor-checks) and reports the active `mode_cap` (`monitor` or `control`). Pass `--smoke` to run a self-cleaning live round-trip smoke test (`session.start` → `status` → `turn.end` → control `lease` if in `control` mode → `session.end`). Exits non-zero if a required check fails.

## `cote add`

```bash
cote add --title <title> [--goal <one sentence>] [--status <1–2 lines>] [--workspace <name>] [--harness <name>] [--profile <name>]
```

Registers the current folder. `--goal` and `--status` are optional. The project key is the normalized git remote, or the path if there is none. The workspace comes from `--workspace` if given, otherwise from your rules. If the rule says `ask`, you are prompted in a terminal; in a script (no terminal) the command fails and asks you to add a rule or pass `--workspace`.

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
cote status [--session-id <id>] [--harness <name>] [--profile <name>] "<up to 5 lines>"
```

Flags must precede the status text argument. Posts a status update and sets the session to **Working**. Without `--session-id`, it uses the last active session for this project.

## `cote emit`

```bash
cote emit --harness <name> (--from-hook <HookEvent> | --type <event-type>) [--session-id <id>] [--payload-json '<json>'] [--profile <name>]
```

Used by harness hooks; you rarely run it yourself. With `--from-hook`, it reads the hook's JSON from stdin and maps it (see [adding a harness](../agents/adding-a-harness.md)). It **always exits 0** and writes nothing to stdout, except the fixed status reminder for Claude Code's `PostToolUse`. Failures go to `emit-errors.log` in the state folder. Set `COTE_DISABLED=1` or place a `.cote-disable` file in a repository (or any parent directory) to silently no-op all hook emissions.

Event types: `session.start`, `turn.end`, `status`, `question`, `permission.request`, `error`, `session.end`, `heartbeat`.

## `cote mode`

```bash
cote mode [set monitor|control] [--profile <name>]
```

Shows or switches the local profile's `mode_cap`. Machines enroll in read-only `monitor` mode by default. Switching to `control` enables `cote inbox` and `cote listen` locally (`remote_approval` remains `off`).

## `cote inbox`

```bash
cote inbox [--harness <name>] [--session-id <id>] [--from-stop-hook] [--profile <name>] [--json]
```

Leases and acknowledges queued owner messages (`answer`, `instruct`, `stop`) for the current project's session, deduplicating against `<state>/delivered-messages.json`. In `monitor` mode with `--from-stop-hook`, exits `0` immediately with empty stdout and zero HTTP calls. In `control` mode with `--from-stop-hook`, outputs `{"decision":"block","reason":"..."}` when messages are delivered and exits `0` silently on empty inbox or offline hub.

## `cote listen`

```bash
cote listen [--harness <name>] [--session-id <id>] [--rewake] [--profile <name>]
```

Requires local `control` mode. Subscribes to wake-only SSE notifications on `messages`, then leases and acknowledges queued messages on wake-up. With `--rewake`, prints delivered messages and exits `2` (Claude Code `asyncRewake` protocol).

## `cote remove` (alias `cote unregister`)

```bash
cote remove [--key <key>] [--workspace <name>] [--harness <name>] [--keep-hooks] [--local-disable] [--dry-run] [--profile <name>]
```

Unregisters the current project: archives it on AgentCote (ending active sessions, closing open requests, and cancelling queued messages while preserving history), clears its cached `last-session` file, and silences local hooks by prepending `<remote-or-path> -> ignore` to `<config>/rules.yaml` (or writing `.cote-disable` when `--local-disable` is set). Pass `--keep-hooks` to only archive on the hub, or `--dry-run` to preview without changing anything.

You can also add `ignore` rules directly with `cote rules add --match "<glob>" --workspace ignore`.

## `cote update`

```bash
cote update [--check] [--version <vX.Y.Z>] [--auto <on|off|status>] [--yes]
```

Checks for or installs checksum-verified (`SHA256SUMS`) AgentCote CLI updates, atomically replaces the binary, and automatically refreshes all installed harness integrations (`claude-code`, `antigravity`, `codex`). If `cote` was installed via Homebrew, prints `brew upgrade fivationhq/tap/cote` instead.

- `--check`: check whether a newer release is available without modifying the binary.
- `--auto on|off|status`: enable or disable automatic updates during `cote doctor` (checked at most once every 24 hours; never runs inside hooks). Set `COTE_NO_UPDATE_CHECK=1` to suppress all update checks.

## `cote reset`

```bash
cote reset [--profile <name>] [--keep-rules] [--skills] [--dry-run] [--yes]
```

Safely removes local AgentCote CLI runtime files and enrolled node credentials (both macOS Keychain entries and `secrets.json`), making it easy to switch from a localhost trial to a remote hub (Docker, Tailscale, or Fly.io) or recover from a broken setup.

| Flag | What it does |
|---|---|
| `--dry-run` | Print every credential, file, and directory that would be removed without changing anything |
| `--yes`, `-y` | Skip the interactive confirmation prompt (required in non-interactive shells and scripts) |
| `--profile <name>` | Remove only the named profile and its enrolled node credentials (keeps other profiles and `rules.yaml`) |
| `--keep-rules` | Keep `<config>/rules.yaml` during a full reset |
| `--skills` | Also remove `~/.agents/skills/project-ops`, `<config>/claude-plugin`, and uninstall `agentcote@agentcote-local` from Claude Code |

`cote reset` uses a strict allowlist of CLI runtime files and **never** removes `private-terms.txt` or any server `pb_data/` directory.

```bash
cote reset --dry-run
cote reset --yes
cote reset --keep-rules --yes
cote reset --profile local --yes
```

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Success (and always, for `emit`) |
| 1 | The command failed (message on stderr) |
| 2 | Usage error: unknown command or bad flags |
