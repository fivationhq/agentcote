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
| [`doctor`](#cote-doctor) | Check readiness (and optionally run `--smoke` or `--apply-update`) |
| [`hook-test`](#cote-hook-test) | Validate installed harness hooks, effective mode, and live hub latency |
| [`debug`](#cote-debug) | Toggle, inspect, or clear the redacted local CLI debug log |
| [`add`](#cote-add) | Register the current project |
| [`scan`](#cote-scan) | Find git repos and optionally register them |
| [`projects`](#cote-projects) | List visible projects |
| [`ls`](#cote-ls) | List active sessions across workspaces |
| [`watch`](#cote-watch) | Live-refresh active sessions in the terminal |
| [`owner-login`](#cote-owner-login) | Pair the CLI as owner using an 8-character pairing code |
| [`steer`](#cote-steer) | Send an instruction, answer, or stop message to an active session |
| [`context`](#cote-context) | Show the current project's summary and recent updates |
| [`status`](#cote-status) | Post a status update |
| [`emit`](#cote-emit) | Send a raw session event (used by hooks) |
| [`mode`](#cote-mode) | Show or switch local `monitor` / `control` mode |
| [`collab`](#cote-collab) | Show or set the local collaboration level (`off`, `info`, `act`) |
| [`chat`](#cote-chat) | Read and post in workspace chat rooms; claim action cards |
| [`peers`](#cote-peers) | List other sessions in Standard projects of this workspace |
| [`memory`](#cote-memory) | Read verified shared memory or propose an entry |
| [`claim`](#cote-claim) | Claim, list or release a branch or file (advisory) |
| [`resources`](#cote-resources) | Report this machine's resources, a plan's usage, or a credit balance |
| [`inbox`](#cote-inbox) | Lease and acknowledge queued owner messages |
| [`listen`](#cote-listen) | Subscribe to wake-only SSE notifications in `control` mode |
| [`remove`](#cote-remove-alias-cote-unregister) | Archive a project and silence local hooks |
| [`update`](#cote-update) | Check for or install checksum-verified CLI updates and refresh hooks |
| [`completion`](#cote-completion) | Generate `zsh`, `bash`, or `fish` shell completion scripts |
| [`reset`](#cote-reset) | Safely clear local CLI config, credentials, and state |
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
cote rules add --match <glob> --workspace <name|ask|ignore> [--mode monitor|control]
cote rules list
```

Globs match the absolute project path or the normalized git remote (`host/owner/repo`). The first match wins. Passing `--mode monitor|control` sets an optional per-rule mode override that takes precedence over the profile's default `mode_cap` for matching repositories (for example, keeping client repos read-only while enabling `control` on personal repos). See [workspace rules](../guide/using.md#workspace-rules).

## `cote doctor`

```bash
cote doctor [--harness <name>] [--profile <name>] [--smoke] [--apply-update] [--json]
```

Runs the checks listed in [troubleshooting](../guide/troubleshooting.md#cote-doctor-checks), reports the active `mode_cap` (`monitor` or `control`, plus any matching per-rule override), and reports `debug_mode` status. Pass `--smoke` to run a self-cleaning live round-trip smoke test (`session.start` → `status` → `turn.end` → control `lease` if in `control` mode → `session.end`). Pass `--apply-update` to install an available CLI update if one is detected (never runs inside hooks). Exits non-zero if a required check fails. It also compares the hub's version with the oldest hub this CLI supports (1.1.0-beta.1) and tells you to upgrade the hub deployment when it is older.

## `cote hook-test`

```bash
cote hook-test [--harness <claude-code|antigravity|codex>] [--two-way] [--profile <name>] [--json]
```

Validates the local harness integration end-to-end: checks Claude Code `hooks.json` (including `asyncRewake: true`), Antigravity `hooks.json`, or the Codex `project-ops` skill; verifies the effective mode (`monitor` vs `control`) for the current directory; measures live `GET /api/cote/me` latency; and with `--two-way`, checks control/inbox readiness and prints actionable next steps if anything is missing.

## `cote debug`

```bash
cote debug [status|on|off|tail|clear] [--lines 50] [--json]
```

Manages local CLI debugging mode. When enabled (`cote debug on`), `emit`, `inbox`, `listen`, `status`, `add`, `doctor`, and `update` write redacted diagnostic entries to a private `0600` log in `<state>/debug.log` (auto-trimmed at 256 KB keeping ~64 KB; strips `Bearer`, `X-Cote-Node-Token`, `cote_nt_…`, passwords, tokens, and secrets).

- `cote debug status [--json]`: show whether debug logging is enabled, log file path, and size.
- `cote debug on` / `cote debug off`: enable or disable debug logging in `config.json`.
- `cote debug tail [--lines 50]`: print the last `N` lines of the redacted debug log.
- `cote debug clear`: truncate the debug log.

## `cote add`

```bash
cote add --title <title> [--goal <one sentence>] [--status <1–2 lines>] [--workspace <name>] [--no-save-rule] [--harness <name>] [--profile <name>]
```

When `cote add` succeeds in a directory that previously matched `ask` in `rules.yaml`, it automatically prepends a rule matching the repository's git remote (or directory path) to that workspace so hooks start reporting immediately (pass `--no-save-rule` to skip).

## `cote link`

```bash
cote link <subdir>
```

Writes a local `.cote.yaml` anchor file (`root: <subdir>`) in a parent/multi-repo workspace folder so `cote` hooks and commands run from the parent folder automatically resolve the nested repository's git remote, project key, and `rules.yaml` workspace. `.cote.yaml` only accepts relative subdirectories contained within the current directory (never `workspace` or `mode`).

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

## `cote ls`

```bash
cote ls [--workspace <name-or-id>] [--harness <name>] [--profile <name>] [--json]
```

Lists active sessions from `GET /api/cote/sessions`. Uses the saved owner token (`cote owner-login`) to view all workspaces, or falls back to enrolled node credentials (scoped strictly to that node's workspace).

## `cote watch`

```bash
cote watch [--interval 5s] [--workspace <name-or-id>] [--harness <name>] [--profile <name>]
```

Continuously refreshes the `cote ls` session table in the terminal (minimum interval `1s`, default `5s`).

## `cote console`

```
cote console [--pair] [--profile <name>]
```

See, answer and steer every session from one terminal. It signs in each time it starts and saves no login or signing key.

1. It opens the dashboard in your browser. Check that the page shows the same code as the terminal, then click Approve. With `--pair`, or over SSH, you type a pairing code from **Account > Session & Mobile** instead.
2. If the hub signs messages, it asks for your signing passphrase. Press Enter to skip; machines that require signatures then refuse your messages.
3. It lists the sessions and tells you when one starts to need you.

| You type | It does |
|---|---|
| `ls`, or Enter | Shows the list, sessions that need you first |
| `1` | Shows session 1 with its question and choices |
| `1 2` | Picks choice 2 of the question. A number that isn't a choice sends nothing |
| `1 some text` | Answers the question in your words, or sends an instruction if nothing is asked |
| `?`, `quit` | Help; leave |

- A session keeps its number until you close the console.
- If the session's question was already open in its own terminal before the console was, the console warns you when you answer: your answer then arrives when the turn ends.
- Pasted text stays one message. In a terminal that doesn't mark pasted text, only its first line is sent.
- A message is sent only if the session is still as you last saw it: same project, same open question. Otherwise nothing is sent and the console shows the session again.
- Permission prompts, calls with several questions, and questions of 2000 characters or more have to be answered in the session's own terminal.
- It needs a terminal, so it can't be used in scripts; use `cote steer` there.
- Signing in needs `https`, except for a hub on the same computer.

## `cote owner-login`

```bash
cote owner-login (--code <XXXX-XXXX> | --clear) [--url <hub-url>] [--profile <name>]
```

Redeems a single-use 8-character pairing code generated on `#/account` (`POST /api/cote/auth/qr/redeem`) and stores the owner auth token in the credential store under `owner:<profile>`, enabling `cote ls` across all workspaces and `cote steer`.

Programs you run on this computer, including agents, can read the saved login and act as you. `--clear` removes it together with a signing key saved by `cote trust --unlock-passphrase`. The pinned owner key and the rule that messages must be signed stay. Copies that were read before stay valid until they expire; **Sign out all other devices** on the Account page ends them.

## `cote steer`

```bash
cote steer --session <id> --text "<message>" [--kind instruction|answer|stop] [--profile <name>] [--json]
```

Queues an owner message (`instruction` maps to `instruct`, plus `answer` or `stop`) to an active session via `POST /api/cote/message`. Requires prior `cote owner-login`.

## `cote context`

```bash
cote context [--limit 5] [--harness claude-code] [--profile <name>] [--json]
```

Shows the current project's title, goal, status and the most recent `--limit` updates. Handy when you continue work on another machine.

## `cote status`

```bash
cote status [--session-id <id>] [--harness <name>] [--profile <name>] "<up to 5 lines>"
```

Flags must precede the status text argument. Posts a status update and sets the session to **Working**. Without `--session-id`, it uses the Claude Code or Codex session that runs the command, else the last active session for this project. `cote inbox`, `cote listen` and `cote chat` do the same.

## `cote outcome`

```bash
cote outcome <paused|dropped|done> [--reason <reason>] [--note "<note>"] [--harness <name>] [--profile <name>]
```

Suggests that the current project is paused, dropped or done. It never changes the project: the suggestion appears on the dashboard's **Portfolio** page, where the owner confirms or dismisses it. A newer suggestion replaces an older one.

Reasons: `too_hard`, `too_expensive`, `waiting`, `no_demand`, `no_time`, `replaced`, `other`. Notes can be up to 500 characters, and the hub refuses text that looks like a key or token. An older hub without this feature answers with an error that asks you to upgrade it.

## `cote emit`

```bash
cote emit --harness <name> (--from-hook <HookEvent> | --type <event-type>) [--session-id <id>] [--payload-json '<json>'] [--profile <name>]
```

Used by harness hooks; you rarely run it yourself. With `--from-hook`, it reads the hook's JSON from stdin and maps it (see [adding a harness](../agents/adding-a-harness.md)). It **always exits 0** and writes nothing to stdout, except the fixed status reminder for Claude Code's `PostToolUse`. Failures go to `emit-errors.log` in the state folder. If the hub can't be reached, the session's newest event stays in `held/` in that folder, and the next hook that reaches the hub sends it (for up to 7 days). With `COTE_AUTH_MODE=proxy` nothing is kept, because only the proxy knows which node it speaks for. Set `COTE_DISABLED=1` or place a `.cote-disable` file in a repository (or any parent directory) to silently no-op all hook emissions.

Event types: `session.start`, `turn.end`, `status`, `question`, `permission.request`, `error` (the turn ended in an error), `session.end`, `heartbeat`.

## `cote ask`

```bash
cote ask [--harness claude-code] [--profile <name>]
```

Claude Code's hook for a question (`PreToolUse` on `AskUserQuestion`); you never run it yourself. It reports the question to the hub like `cote emit` does. It then waits for your answer only when all of these are true:

- the project is in `control` mode;
- a [`cote console`](#cote-console) is open;
- Claude asked one question, not several at once, and not a text of 2000 characters or more.

While it waits, the session shows "Waiting for an answer in cote console. Esc skips the question." Your answer from the console or the dashboard goes straight to Claude. The wait ends without an answer when you close the console, when the question is closed, after 10 minutes, after 10 seconds without a connection to the hub, or when you change the machine's settings: back to `monitor` mode, another hub, or another workspace for this folder. Claude Code then asks in the session's own terminal, as it does without a console.

It **always exits 0**. In `control` mode it gives the hub up to 6 seconds to take the question, because the hub sends its alerts first. Signed control (`require_signed_control`) applies to these answers too.

## `cote mode`

```bash
cote mode [set monitor|control] [--profile <name>]
```

Shows or switches the local profile's `mode_cap`. Machines enroll in read-only `monitor` mode by default. Switching to `control` enables `cote inbox` and `cote listen` locally (`remote_approval` remains `off`).

## `cote collab`

```bash
cote collab [status | set off|info|act | delegate on|off] [--yes] [--profile <name>]
```

Shows or sets the local collaboration level for the profile. Default `off`. `info` allows chat, memory, claims and peers; `act` also allows claiming action cards the owner approved (asks for confirmation unless `--yes`). The project must also be **Standard** on the hub. `delegate on` (default) tells sessions to handle hub work in a subagent or background job and post one summary line; `delegate off` handles it inline. Changing the level sends the machine's limits to the hub right away.

## `cote chat`

```bash
cote chat rooms [--json]
cote chat members <room>
cote chat read <room> [--unread] [--since <seq>] [--limit 50] [--no-ack] [--json]
cote chat send [--to <member>] [--kind note|ask|answer|handoff|review|action] <room> <message>
cote chat claim|done|cancel <card-id>
```

Needs `collab info`; `claim`, `done` and `cancel` need `collab act`. `read` wraps each message in an envelope (untrusted peer text, or an owner room message) and moves this node's read cursor unless `--no-ack`; this node's own posts in this project don't count as unread. `--limit` is at most 100. `--json` prints the raw messages without an envelope. `send` takes everything after the room as the message, so put flags before the room. In a moderated room the post waits for the owner. Posts of kind `handoff`, `review` or `action` become cards that the owner must approve before anyone can claim them. `read` shows each card's id and status as `[ACTION CARD <id>, status …]`. Only the session that claimed a card can mark it done; finished or cancelled cards can't change again.

On `collab act` machines with `cote trust --require-signed`, `read` (text and `--json`) leaves out cards whose owner approval doesn't verify. With `collab info`, cards show without their text. `claim`, `done` and `cancel` check the card first and change it only if it still has the text that was checked; `done` and `cancel` still work after the approval's 24-hour window.

## `cote peers`

```bash
cote peers [--harness <name>] [--session-id <id>] [--json]
```

Lists sessions in Standard projects of this workspace that haven't ended, including this one (marked). Needs `collab info`.

## `cote memory`

```bash
cote memory list [--json]
cote memory get <key>
cote memory propose [--category decision|contract|gotcha|rule] <key> <body...>
```

`list` and `get` show entries the owner has published or verified, and mark the verified ones. `propose` sends an entry for the owner to review on the Chat page (default category `gotcha`); put flags before the key. Never put secrets in memory: the hub refuses text that matches common key and token patterns, as a best-effort check.

## `cote claim`

```bash
cote claim <branch-or-file> [--ttl 30m] [--note "…"]
cote claim list
cote claim release <branch-or-file>
```

Advisory claims so other sessions in the project avoid a branch or file for a while. `--ttl` defaults to 30 minutes, at most 4 hours. Flags may come before or after the name.

## `cote resources`

```bash
cote resources scan [--push] [--every 60m] [--share-with-peers] [--json]
cote resources quota --harness <name> [--used <pct> | --remaining <pct>] [--resets <time>] [--plan <tier>] [--credits "…"] [--push]
cote resources add --name "<name>" [--category cloud|api|local_model|compute|other] [--credits "…"] [--status available|in_use|exhausted] [--in-use] [--push]
```

- `scan` probes hardware, Ollama and LM Studio models (models that Ollama runs in its cloud are listed separately as hosted, and have `"hosted": true` in `--json`), cloud CLIs and which common API-key variables are set (names only, never values). With `--push` it reports them, plus the machine's own limits (collaboration level, control mode, signing). `--every <duration>` (at least `1m`) repeats the scan and always pushes. `--share-with-peers` lets the hub include this machine's hardware, local models, cloud tools and session items (which can carry credits and notes you entered) in the peer listing that other Standard-project sessions in the workspace can read. The CLI doesn't show it yet.
- `quota` reports a plan's usage and next reset. `--resets` takes an RFC 3339 time or a duration such as `3h30m`, `2d` or `1d12h`. For Claude Code and Codex it also sends a hash of the local account id, so machines on one account share a row.
- `add` reports a credit balance or session item, for example `--name "Google Colab" --credits "84 CU"`.

`quota` and `add` push by default. Never pass keys or tokens to these commands.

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

## `cote trust`

```bash
cote trust [--require-signed | --allow-unsigned] [--unlock-passphrase] [--passphrase-env <VAR>] [--clear] [--profile <name>] [--json]
```

Fetches the owner's active Ed25519 control-signing public key from `GET /api/cote/signing-key`, pins its public key and 16-char fingerprint (`XXXX-XXXX-XXXX-XXXX`) into the active profile, and configures local signature enforcement:

- `--require-signed`: reject any unsigned, tampered, expired, or replayed control message locally in `cote inbox` and `cote listen` without acknowledging it.
- `--allow-unsigned`: keep the key pinned (verifying any signed message strictly) while allowing unsigned messages.
- `--unlock-passphrase`: decrypts the owner's zero-knowledge encrypted backup (passphrase from stdin or `--passphrase-env`) and stores the signing seed in OS Keychain so `cote steer` signs control messages automatically.
- `--clear`: removes the pinned public key and local signing seed, disabling strict signing.

You can also toggle strict enforcement with `cote mode set control --require-signed` or `cote mode set control --allow-unsigned`, and inspect your signing status with `cote mode` or `cote doctor`.

## `cote remove` (alias `cote unregister`)

```bash
cote remove [--key <key>] [--workspace <name>] [--harness <name>] [--keep-hooks] [--local-disable] [--dry-run] [--profile <name>]
```

Unregisters the current project: archives it on AgentCote (ending active sessions, closing open requests, and cancelling queued messages while preserving history), clears its cached `last-session` file, and silences local hooks by prepending `<remote-or-path> -> ignore` to `<config>/rules.yaml` (or writing `.cote-disable` when `--local-disable` is set). Pass `--keep-hooks` to only archive on the hub, or `--dry-run` to preview without changing anything.

You can also add `ignore` rules directly with `cote rules add --match "<glob>" --workspace ignore`.

## `cote update`

```bash
cote update [--check] [--version <vX.Y.Z>] [--force] [--refresh-hooks] [--auto <on|off|status>] [--json] [--yes]
```

Checks for or installs checksum-verified (`SHA256SUMS`) AgentCote CLI updates, atomically replaces the binary, and automatically refreshes all installed harness integrations (`claude-code`, `antigravity`, `codex`). Prefers the configured hub's `/api/cote/version` endpoint before falling back to GitHub Releases. If `GITHUB_TOKEN` (or `GH_TOKEN`) is set, it is attached **only** on requests to `api.github.com` / `github.com` (useful for private repos or higher rate limits). If `cote` was installed via Homebrew, prints `brew upgrade fivationhq/tap/cote` instead.

- `--check`: check whether a newer release is available without modifying the binary.
- `--force`: reinstall even if already on the target version.
- `--refresh-hooks`: refresh installed harness skills/hooks without downloading a binary.
- `--json`: output machine-readable JSON.
- `--version <vX.Y.Z>`: install a specific release tag.
- `--auto on|off|status`: enable or disable automatic update notices during `cote doctor` (checked at most once every 24 hours; never auto-downloads inside hooks; run `cote doctor --apply-update` or `cote update` to install). Set `COTE_NO_UPDATE_CHECK=1` to suppress all update checks.

## `cote completion`

```bash
cote completion <zsh|bash|fish>
```

Prints a shell completion script for all `cote` subcommands and flags. Example for zsh:

```bash
cote completion zsh > "${fpath[1]}/_cote"
```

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
