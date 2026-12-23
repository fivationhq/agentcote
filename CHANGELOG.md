# Changelog

All notable changes to AgentCote are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning 2.0.0](https://semver.org/) (see [docs/VERSIONING.md](docs/VERSIONING.md)).

## [Unreleased]

## [1.3.0] - 2026-12-23

### Added

- **`cote console`: one terminal for every session.** It lists all sessions, tells you when one needs you, and sends your answers and instructions. Sign in by clicking **Approve** in your browser; no login or signing key is saved. A message is sent only if the session is still as you last saw it.
- **Answer a waiting Claude Code question from elsewhere.** In `control` mode, while a console is open, a session waits up to 10 minutes for your answer and carries on as soon as you send it. Without a console nothing changes: the question appears in the session's own terminal.
- **`cote owner-login --clear`** removes a saved login and signing key.

### Changed

- Claude Code sessions get the status reminder once per interval. Before, it came back after every tool call until a status was posted.
- An answer that reaches a session at the end of its turn now says which question it belongs to.
- A question that was answered in the session's own terminal is closed on the dashboard right away.
- Several questions asked at once show as "3 questions. Answer them in the session's own terminal." with each question listed.
- The dashboard offers no reply to several questions asked at once, or to one that was too long to show in full. Only the session's own terminal can answer those.
- `cote steer --kind answer` answers the session's newest open question. Older open questions stay open; before, it closed them all.

### Fixed

- A background agent that waits for a permission keeps its session on "Needs you" when the main turn ends.
- **Every session that needs you has its own card** and its own alert, also when several run in the same project on the same machine. Before, only one of them showed.
- **An instruction only reaches the project it was written for.** If a session moves to another project, instructions and answers wait until it is back, and expire after 24 hours. A request to stop still arrives everywhere.
- **The board catches up after an outage.** If the hub can't be reached, each session's newest event is kept on the machine and sent by the next hook that gets through, for up to 7 days. Before, a session that ended during an outage could show "Needs you" for ever.
- **Sessions in the same project no longer get mixed up.** `cote status`, `inbox`, `listen` and `chat` belong to the Claude Code or Codex session that runs them. Before, they used the project's last active session, so one session's status could close another one's question. Several Codex sessions in one project now show as separate sessions.
- A hook that reports an event finishes within 3 seconds also when the hub answers slowly. Before, a slow sign-in followed by a slow reply could take 4.
- With several harnesses enrolled, commands run by Codex report as Codex without `--harness codex`.
- **The board shows the right state after the first turn.** A Claude Code session is Working again when you send a prompt or a message wakes it, leaves "Needs you" once an approved tool has finished, and is Idle when a turn stops on an error, a plan limit or <kbd>Esc</kbd>. Antigravity turns that end in an error are Idle too.
- A session no longer stays on "Needs you" until its next report after you answered its question.
- The README said that an answer from the dashboard frees a session that is waiting at a question. It only arrives at the end of the turn, unless a console is open.
- `cote ls`, `cote watch` and peer text no longer pass terminal control characters or direction overrides to your terminal.
- Claude Code's question dialog no longer shows up on the dashboard as a second entry, a permission prompt with raw JSON.

### Upgrade notes

- **Hub first**, then the CLI (`brew upgrade fivationhq/tap/cote` or `cote update`), then `cote update --refresh-hooks` on each machine and restart open Claude Code sessions. The hub adds one field to messages by itself (migration `a08`); it needs no action from you.
- `cote console` needs the upgraded hub and says so on an older one. Older CLIs keep working with the new hub.

## [1.2.0] - 2026-12-19

### Added

- **Portfolio page.** What happened to every project you started, by year: how many you started, finished, paused or dropped, why, and how many days you worked on them. It asks about projects that went quiet, and about stopped ones with new work. Several repos can be joined into one project. This history stays when old events, sessions and machines are removed.
- **`cote outcome done|paused|dropped`** lets a session suggest how a project ended. Nothing changes until you confirm it on the Portfolio page.

### Changed

- **The setup tour and the built-in FAQ cover the newer pages:** Portfolio, Chat, Resources and Security. The desktop sidebar links to the Security page.
- **The phone menu fits on one row again.** Since Chat was added, Account had wrapped onto a second row.
- **Deleting a project or workspace in the dashboard keeps a history entry** (title, repo, dates, work days, outcome, notes) unless you untick the box. API calls without `keep_history` erase everything, as before.

### Upgrade notes

- **Hub first.** Take a backup, then deploy. A migration adds the project history and fills it from your existing projects; nothing else is changed. If the dashboard says a new version is available, click **Reload to update**.
- **CLI:** `brew upgrade fivationhq/tap/cote` (or `cote update`), then `cote update --refresh-hooks` so your agents learn about `cote outcome`.
- The first time you open the Portfolio page after upgrading, your old, quiet and archived projects appear under "Needs an answer". Go through them once, or leave them. Start dates are estimated from the events still stored, or unknown.
- `cote outcome` needs the upgraded hub. Older CLIs keep working.

## [1.1.1] - 2026-12-19

### Fixed

- **Deleted and revoked machines leave the Resources and Security pages.** Deleting a workspace or machine left its hardware, models, CLIs, credits and limits on both pages under a short id, and they still counted in the totals. They are now hidden at once, and the hub deletes a deleted machine's rows within about five minutes, including rows left behind by earlier versions. A revoked machine's rows are hidden too, and deleted soon after you prune it. A plan account that no machine uses any more is hidden, and deleted once it hasn't been reported for 30 days. On the Resources page, "Show gone" lists hidden rows until they are deleted.
- **A merged plan no longer shows a removed machine's last value.** The value now comes from machines that are still active, or from your own edit, and the machine filter finds the merged row.
- **Hosted Ollama models no longer count as local.** Ollama lists its cloud models next to the ones on your machine. `cote resources scan` and the Resources page now show them separately as hosted models. `scan --json` keeps them in `local_models`, marked `"hosted": true`.

### Upgrade notes

- Upgrade the hub and the CLI, then run `cote resources scan --push` on each machine that uses Ollama's cloud models. Restart any running `cote resources scan --every`. Until every CLI on a machine is upgraded, its hosted models can still count as local.

## [1.1.0] - 2026-12-17

The first stable 1.1 release. It contains everything in 1.1.0-beta.1 and 1.1.0-beta.2 below. Homebrew and the `latest` release move to 1.1.0.

### Highlights

- **Opt-in collaboration between sessions (beta).** Workspace chat rooms with moderation, turn budgets and rate limits; action cards that agents claim only after you approve them; shared memory you verify; advisory claims on branches and files; `cote peers`. Off by default: a project must be set to Standard on the hub and the machine must run `cote collab set info` or `act`.
- **Resources page.** Hardware, local models, CLIs and which providers have an API-key variable set (never the value), per machine, and plan usage, credits and reset times per account, with the source and age of plan limits. Key values never leave a machine, and account ids only as a hash.
- **Security page** with the hub's settings and each machine's own limits.
- **Hub version** in the dashboard, and a CLI/hub version check in `cote doctor`.
- **Documentation** for all of the above: README, user guide, security guide, troubleshooting, CLI, API and configuration references, and the agent guide.

### Fixed (since 1.1.0-beta.2)

- **Isolated now only limits collaboration.** An Isolated project stays out of chat, peers, memory and claims, but your machines in the workspace see its project and sessions again, as in 1.0. In the betas, a project registered with `cote add` was hidden from other machines (`cote context` said "not found" there), while projects from 1.0 showed Isolated but stayed visible. Migration `a06_isolation_scope` restores the 1.0 visibility rule and marks projects without a setting as Isolated.
- **Verifying a memory entry checks it is the text you reviewed.** If an agent changed the entry's text or category after the Chat page loaded it, the hub refuses with `409 memory_changed`.
- **Action cards are checked everywhere.** On `collab act` machines with `cote trust --require-signed`, `cote chat read --json` now leaves out cards whose approval doesn't verify, as text output already did. `cote chat claim|done|cancel` check the card first, and claim, done and cancel name the checked text, so the hub refuses them if the card changed in between (`409 card_changed`). With `collab info`, `--json` no longer shows card text. An owner's own action card waits for a signed approval when signing is on, and approving it doesn't use an agent turn. Only the session that claimed a card can mark it done, a claim whose session was deleted can be cancelled or claimed again, `done` and `cancel` keep working after the approval expires, and finished cards can't change again.
- The CLI now needs a 1.1.0 hub (`cote doctor` checks it); against a beta hub, card commands say to upgrade it.
- `cote chat read` shows each card's id, so `collab act` users can claim it.
- Turning a project back to Isolated with "redact history" now redacts all of its messages, not only the first 500.
- The skill installed for Codex and Antigravity, and the one in the Claude Code plugin, now include the collaboration rules. A test keeps them equal to `skills/project-ops/SKILL.md`.
- Releases now also run the server and dashboard tests before publishing.

### Known issues

See [docs/known-issues.md](docs/known-issues.md).

### Upgrade notes (from 1.0.x)

- **Hub first.** Snapshot the volume (or take a backup) and run the restore rehearsal, then deploy. Migrations add the chat, memory, claims and resources collections. A 1.1 CLI against a 1.0.x hub says the hub is too old for the new commands; everything else keeps working.
- **CLI:** `brew upgrade fivationhq/tap/cote` (or `cote update`), then `cote update --refresh-hooks` to refresh the skill and plugin, and `cote doctor`.
- If you used the 1.1 betas, run `cote resources scan --push` on each machine once after upgrading the hub.
- Collaboration stays off until you turn it on per project and per machine.

## [1.1.0-beta.2] - 2026-12-17

Beta. Install it explicitly (see Upgrade notes); Homebrew and "latest" stay on 1.0.x.

### Upgrade notes

- **Installing this beta CLI.** `curl -fsSL https://github.com/fivationhq/agentcote/releases/download/v1.1.0-beta.2/install.sh | sh -s -- --version v1.1.0-beta.2`, then `cote doctor`. Config is kept. The same `PATH` advice as 1.1.0-beta.1 applies.
- **Deploy the hub too.** The unread, version and cache fixes are in the hub. This CLI still works with a 1.1.0-beta.1 hub, but a hub built before this release reports its version as 1.0.0 (unless `COTE_VERSION` is set), so `cote doctor` asks you to upgrade it. Snapshot the volume before deploying.

### Added

- **Hub version in the dashboard.** The sidebar (and the mobile top bar) shows the hub's release version, linked to Status & Debug. The hub now reports its real version: the image bakes in `VERSION`, and the `COTE_VERSION` env var still overrides it.
- **CLI and hub version check.** `cote doctor` compares the hub's version with the oldest hub this CLI supports and tells you to upgrade the hub deployment when it is older. A command that calls an API the hub does not have now says so, instead of printing a bare 404 or failing to parse the dashboard page.
- `cote resources quota --resets` accepts days: `2d`, `7d`, `1d12h`.

### Fixed

- Flags written after arguments were silently ignored, for example `cote claim branch:x --ttl 5m --note "..."` used the default TTL, no note and the wrong session. Commands whose arguments are names (`claim`, `chat rooms|members|read|claim|done|cancel`, `memory list|get`, `collab`, `mode`, `peers`) now take flags anywhere and reject unknown ones, so a typo such as `--profiel` stops the command instead of running it with defaults. Commands that take free text (`status`, `chat send`, `memory propose`) still read flags only before the text, so the text is never taken as flags. `--` ends flags.
- `cote reset` rejects stray arguments (`cote reset Acme --yes` no longer resets everything), and `cote mode` and `cote collab` reject extra arguments.
- `cote collab set`, `cote mode set` and `cote trust` now send the machine's collaboration ceiling and signing rule to the hub right away, so the Security page no longer waits for the next `cote resources scan --push`.
- Chat posts from your own machine in the same project no longer count as unread (read cursors are kept per machine and project), and `cote chat read --unread` leaves them out. Unread counts now count the messages that still exist, so messages removed by retention no longer stay unread forever.
- The hub sends `Cache-Control: no-cache` for dashboard files, and the offline cache revalidates with the hub on every load, so a new deploy shows up after one reload (the "Reload to update" banner). Unknown `/api/` routes now return 404 instead of the dashboard page.
- Chat rooms without a member list showed a stray "null".
- Saving a project's collaboration setting now shows a confirmation.
- `cote chat claim|done|cancel`, `chat send|read|members|rooms`, `memory` and `claim` help now show their arguments, including the card id.

## [1.1.0-beta.1] - 2026-12-17

Beta. Install it explicitly (see Upgrade notes); Homebrew and "latest" stay on 1.0.x.

### Added

- **Resource inventory (stage 1).** Each resource now appears once. Machine items (hardware, local models, CLIs, API presence) are grouped by installation. An installation is a random id the CLI stores and sends as `X-Cote-Install`. The hostname is only a label, and two installations that share a hostname are not merged. Plans and credits are kept per account fingerprint or per node.
- **Access evidence comes only from each node's own reports** (`resource_access`). Merging rows in the dashboard is display-only and never grants access.
- **Limits show their source and age.** The source is "reported" or "owner". A limit is marked stale after `refresh_interval_min` (default 60). An owner edit holds until a newer report for that field. An unknown percentage is shown differently from 0% (exhausted).
- **Report rules.** Hardware, local model, CLI and API lists replace the old list on each report. Quotas and session items are additive. Every session item now shows as a credit row, and its category is kept.
- **Archiving.** Items not seen for 30 days are archived and hidden unless "gone" is ticked.
- **Resources page** (`#/resources`) with filters kept in the URL, a summary, an edit dialog and merge.
- **Security page**, read-only, with a hub layer and a machine layer (collaboration, signatures, machines).
- **Machine limits.** `cote resources scan --push` now also reports each machine's own local limits (collaboration ceiling, remote change mode, require signed). The hub shows them read-only.
- **One row per account.** `cote resources quota` for Claude Code and Codex now sends a fingerprint: a hash of the local account identity (Claude Code: account and organization from `.claude.json`; Codex: the account id in `auth.json`). Only the hash leaves the machine. Machines on the same account share one plan row, and the newest report wins. A node that reports a different account for a harness is moved to the new row. Harness names are normalised (`claude`, `Claude-Code` → `claude-code`). Other harnesses, or machines where no id is readable, keep one row per node. Limit: Codex's account id is the ChatGPT workspace, so all seats in one Team workspace share one Codex row.
- **Installation id is pinned.** A node keeps the first `X-Cote-Install` id it sends. A resource report under a different id is refused with `409 installation_mismatch`, so a node cannot write another machine's rows (for example when node tokens are copied to a second machine). Status and events keep working. To move a node, re-enroll it, or clear its `installation` field in the admin UI.
- **Hub work can stay out of the main session.** `cote collab delegate on|off` (default on) controls whether sessions are told to handle hub work (chat, notices, later tasks) in a subagent or background job and post one summary line. The unread-chat hint and the project-ops skill carry the advice. Harnesses without subagents handle it inline.
- **Collaboration levels are explained.** The Security page and `cote collab status` say what each level allows. `info` lets agents read team chat and notices, but not claim action cards or tasks. `act` also lets them claim action cards the owner approved. These are limits the cote CLI enforces on that machine.
- Migration `a05_resource_hub` adds `resources`, `resource_access`, `machine_policy`, `hub_policy` and `nodes.installation`.

### Upgrade notes

- **Installing this beta CLI.** Homebrew and the `latest` release stay on 1.0.x. Install the beta explicitly: `curl -fsSL https://github.com/fivationhq/agentcote/releases/download/v1.1.0-beta.1/install.sh | sh -s -- --version v1.1.0-beta.1`. It installs to `~/.local/bin`; put that ahead of Homebrew in `PATH` (or `brew uninstall --cask cote` first), then run `cote setup-harness` and `cote doctor`. Config is kept. To go back: `brew install fivationhq/tap/cote`.
- Before deploying, snapshot the volume and run the restore rehearsal.
- Existing entries are not carried over to the new Resources page. After the upgrade, run `cote resources scan --push` on each machine, and re-enter quotas and credits with `cote resources quota ... --push` and `cote resources add ... --push`.

### Fixed

- Dashboard approvals of action cards are signed when signing is enabled, and refused when they cannot be signed.
- Removing a session no longer widens access to rooms that listed that session. Room memberships that lost their session before this release are kept as project-wide, so owners of beta hubs should review room members.
- The hub now rejects unsigned approvals of action cards when signing is enabled, and refuses room members whose session belongs to a different project.

## [1.0.3] - 2026-12-16

### Fixed
- The status-update reminder printed by the Claude Code PostToolUse hook and the Antigravity PreInvocation hook was not valid JSON (unescaped quotes), so Claude Code reported "Hook output looks like a JSON object but is not valid JSON". A test now checks both reminders parse.

## [1.0.2] - 2026-12-14

### Fixed
- **Homebrew install:** the release now publishes the `cote` cask to `fivationhq/homebrew-tap`, so `brew install fivationhq/tap/cote` works. GoReleaser accepts only `{{ .Env.VAR_NAME }}` in token fields. The `cote` binaries are otherwise unchanged from 1.0.0.

## [1.0.1] - 2026-12-14

### Fixed
- Attempted fix for Homebrew cask publishing. The cask step still failed; see 1.0.2.

## [1.0.0] - 2026-12-14

### Added
- **Out-of-the-box workspace linking & rule ergonomics (`cote link`, `cote add`, `cote init`, `cote doctor`):** Added `.cote.yaml` workspace anchoring (`cote link <subdir>`) so IDEs opened on parent/multi-repo folders resolve nested git repos automatically (with strict path-traversal protection); `cote add` now auto-saves unmatched workspace rules (opt-out `--no-save-rule`); `cote init` sets `* -> <workspace>` automatically for single-workspace users; and `cote doctor` / `cote hook-test` now surface dropped hook events from the last 24 hours.
- **Adaptive desktop Left Sidebar & mobile Bottom Tab Bar (`dashboard/`):** Reorganized the dashboard into 4 primary sections (`Board`, `Fleet`, `System`, `Account`) with a collapsible left sidebar on desktop (`>= 900px`, icon-rail toggle + live `Needs you` badge), a compact header + 4-tab bottom bar on mobile (`< 900px`), section pill sub-navs, 4-tab `#/p/<id>` (`Overview | Sessions | History | Settings`), 4-tab `#/account` (`Session & Mobile | Security | Alerts & Data | App & PWA`), a 5-step scenario-aware **Quick Tour & Setup Guide**, and PC keyboard shortcuts (`/` search, `g b/f/s/h/a`, `?` shortcuts).
- **Ed25519 Signed Control Messages (`cote-sig-v1`):** Client-side WebCrypto Ed25519 key generation & passphrase-encrypted zero-knowledge backup (`PBKDF2-SHA256` + `AES-256-GCM`), server `signing_keys` & `messages.sig_*` envelope storage (`7_control_signing.js`), CLI `cote trust [--require-signed]` key pinning + `seen_nonces` replay dedup, explicit `Signed` / `Unsigned` badges across the board/queue/history, and immediate `X-Cote-Mode` / `X-Cote-Signed` node telemetry sync.
- **7-day owner logins, session countdown, & configurable `1–60 min` status interval:** Extended owner JWT duration to 7 days (`8_auth_duration.js`) with a live countdown pill and 1-tap **Extend session**, lowered minimum `status_interval_min` from 5 to 1 minute (`9_interval_min.js`, default remains 5 min), and added inline two-step confirmation for **End session**, **Clear all stale**, and **Delete** on registered idle project cards.
- **Mobile QR login, Dark Mode, Alert Webhooks, Built-in FAQ, & Debugging Mode:** Added 90-second single-use QR login + 8-character iOS PWA code (`server/qr_login.go`), automatic/manual dark theme, outbound Slack/Discord/ntfy/generic webhooks (`6_features.js`), searchable `#/help` FAQ (including real-time vs. waiting times and local-model setups), `#/doctor` Debugging Mode + `cote debug`, `cote ls` / `cote watch` / `cote owner-login` / `cote steer` / `cote hook-test` / `cote completion`, and automatic/manual PWA update checks (`sw.js`).
- **Docker Demo & Multi-Agent Dev Sandboxes:** Added `docker-compose.demo.yml` (zero-key interactive simulator across `Acme`/`Globex`/`Personal`) and `docker-compose.sandbox.yml` (`sandbox/Dockerfile` with `cote`, Claude Code CLI, Codex CLI, and host Ollama/Antigravity bridge docs).
- **Streamlined CLI packaging:** Focused `.goreleaser.yaml` on Homebrew (`brew install fivationhq/tap/cote`), static cross-platform tarballs (`install.sh`/`install.ps1` + `cote update`), and building from source (removed `.deb`/`.rpm`/`.apk` and Scoop manifests).
- **Progressive Web App (PWA) & Add to Home Screen:** Added `manifest.webmanifest`, padded PNG app icons (`apple-touch-icon.png`, `icon-192.png`, `icon-512.png`), a static-shell-only service worker (`sw.js`, strictly bypassing `/api/*` and `/_*`), iOS safe-area insets, a dismissible mobile install banner on `#/`, and an install card on `#/account`.
- **Cloud / headless node tokens, native Antigravity hooks, & `cote update`:** Added revocable `cote_nt_…` node tokens (`POST /api/cote/node/token`, `X-Cote-Node-Token`, `#/enroll` Section 3 generator), zero-config headless CLI mode (`COTE_HUB_URL` + `COTE_AUTH_MODE=proxy` / `COTE_NODE_TOKEN`), native Antigravity `hooks.json` adapter (`cli/internal/antigravity/` with `SessionStart`, `PreToolUse` `ask_question`, `PreInvocation` reminder, and P2 `Stop` continuation), server-driven `status_interval_min` caching, `GET /api/cote/version`, and checksum-verified `cote update` (with `--check`, `--auto on|off|status`, and 24h cached check in `cote doctor`).
- **Queued steering message editing & 5-minute default status interval:** Added transactional `POST /api/cote/message/update` (rejects with `409` if already leased/acked), inline **Edit** and **Cancel** controls for queued messages on board cards and `#/p/<id>`, and reduced the default status reminder interval (`COTE_STATUS_INTERVAL_MIN` and new workspace defaults) from 30 minutes to 5 minutes.
- **Project unregister / archive / delete lifecycle:** Added `cote remove` (alias `cote unregister`), `workspace: ignore` rules in `rules.yaml`, `POST /api/cote/project/archive` (ends active sessions, closes open requests, cancels queued messages, ignores passive hook events while preserving history), owner-only `POST /api/cote/project/delete` (atomic cascade wipe), collapsible **Show archived** toggle with one-click **Unarchive** on `#/`, and two-step inline **Delete permanently** on `#/p/<id>`.
- **Phase P2 opt-in control:** Server `messages` collection + lease/ack/cancel/end routes (`POST /api/cote/{message,message/cancel,session/end,lease,ack}`), CLI `cote mode`, `cote inbox` (Stop-hook next-turn delivery with monitor-mode zero-HTTP guardrail and local ID dedup), `cote listen --rewake`, `cote doctor --smoke`, dashboard clickable question replies, inline Steer/Wrap-up controls, delivery status badges, and `#/p/<id>` **Update & Event History** timeline.
- **Account & Security page (`#/account`):** Owner self-service password change (signing out other sessions), safe Authenticator App QR migration (`POST /api/cote/account/totp/{init,confirm}`), and one-time recovery code regeneration (`POST /api/cote/account/totp/recovery-codes`), all with `Cache-Control: no-store`.
- **Harness opt-out & `/reload-plugins` guidance:** Added `cote setup-harness --harness <name> --disable`, `COTE_DISABLED=1` env opt-out, `.cote-disable` per-repo opt-out, and `/reload-plugins` activation tip for already-open Claude Code sessions.
- **Board session deduplication:** Duplicate active sessions sharing the same `(project, node)` collapse into a single card with a `+N session` badge while keeping distinct nodes separate.
- **Authenticator App QR MFA + 8 one-time recovery codes:** Zero-SMTP RFC 6238 TOTP MFA (`server/totp.go`, `server/pb_migrations/3_totp.js`, server-rendered SVG QR via `rsc.io/qr`, `last_used_step` replay protection, 5-attempt per-`mfaId` lockout, and 8 SHA-256-hashed single-use recovery codes with Copy/Download `.txt` on setup). Email OTP via SMTP remains supported as an optional alternative.
- **`cote reset` CLI command:** Safely removes local CLI config (`config.json`), workspace rules (`rules.yaml`, optional `--keep-rules`), enrolled node credentials (macOS Keychain / `secrets.json`), session state cache, and optionally installed harness skills/plugins (`--skills`), with `--dry-run`, `--profile`, and non-interactive `--yes` safeguards while never touching `private-terms.txt`.

- **Self-hosted PocketBase server (`server/`):** Pinned PocketBase `v0.43.1` build from source with forward-only JS migrations, strict node-least-privilege collection rules, mandatory owner MFA (password + email OTP; optional loopback-only `COTE_LOCAL_NO_MFA=1`), one-time owner bootstrap with starter workspaces, per-workspace node enrollment with atomic workspace creation and immediate revocation, event ingest with 4 KB payload truncation and server-authoritative timestamps, staleness cron, owner readiness endpoint (`GET /api/cote/status`), and public-edge admin guard.
- **`cote` CLI (`cli/`):** Monitor-only Go binary with 2 s network timeouts isolated to `cli/internal/coteclient`; `init`, `login`, `enroll`, `setup-harness`, `rules`, `add`, `scan`, `projects`, `context`, `status`, `emit`, `doctor`, and `help` commands; macOS Keychain and mode-`0600` file credential storage.
- **Harness integrations (`adapters/`, `skills/`):** Embedded Claude Code monitor-only plugin (hooks + `project-ops` skill) and `project-ops` skill for Codex and Antigravity.
- **Mobile-first dashboard (`dashboard/`):** Vanilla JS SPA with zero `innerHTML` data sinks, workspace focus filter, live realtime board, enrollment approval, project detail, node management, workspace management, and server readiness status.
- **Deployment & distribution:** `docker-compose.yml`, `docker-compose.tailscale.yml`, Fly.io staging/production config (`server/fly.toml`, `docs/deploy-fly.md`), backup restore rehearsal (`scripts/restore-rehearsal.sh`), checksum-verifying installers (`install.sh`, `install.ps1`), and GoReleaser multi-OS/Linux package config (`.goreleaser.yaml`).
