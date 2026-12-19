# Security and privacy

AgentCote sits next to your agent sessions, so it's built to be **low-risk by default**. This page explains what it can and can't do, and what you're responsible for.

## What AgentCote never does

| Never | Why it matters |
|---|---|
| Holds your Anthropic, OpenAI, Google or other vendor logins | A compromised hub can't run up bills or read your chats with those services |
| Sends owner instructions into a session unless you opt in | Monitor-only by default: the hooks report and never return instructions. Owner control is a local opt-in (`cote mode set control`). Collaboration is a separate opt-in, below |
| Blocks or slows a session | Every network call has a 2-second timeout; `cote emit` always exits successfully, even when the hub is down. One exception, only in `control` mode: while you have a `cote console` open, a Claude Code question waits for your answer for up to 10 minutes (Esc skips it) |
| Lets one machine see another workspace | Nodes can only report about, and read, their own workspace |
| Lets a machine write to the database directly | All writes from machines go through checked `/api/cote/*` routes |
| Contacts third parties | The dashboard and this project's website load no external fonts, scripts or trackers |

## Who can do what

| Actor | Can | Can't |
|---|---|---|
| **Owner** (you) | Everything on the dashboard: approve and revoke machines, manage workspaces and projects | Sign up a second account (public sign-up is disabled) |
| **Node** (a harness on a machine, in one workspace) | Register projects, report events and report resources for its own workspace; read its own workspace's projects and sessions; use chat, memory and claims for Standard projects in that workspace (the `cote` CLI does so only after `cote collab set`) | Write to any collection directly, read other workspaces, decide or send anything, change its own workspace or revoke status |
| **Revoked node** | Nothing: every route refuses it, and live updates stop | |
| **Anyone else** | Load the login page | Read or write any data |

These rules are enforced in the server and pinned by a test that checks every combination of actor, collection and operation (272 cases). The test runs on every commit and every PocketBase upgrade.

## Logging in

- For remote deployments (Docker, Tailscale, Fly.io), the owner logs in with **password + Authenticator App TOTP (QR code)** — or optionally **email OTP** if SMTP is configured.
  - TOTP uses RFC 6238 HMAC-SHA1 with a 160-bit Base32 secret stored in an internal `totp_secrets` collection whose REST API rules are all `null` (inaccessible to anonymous callers, nodes, and even owner collection reads).
  - The QR code is rendered server-side as an SVG data URL (zero third-party requests), paired with **8 SHA-256-hashed single-use recovery codes** shown once at setup.
  - Verification enforces ±1 time-step skew tolerance, `last_used_step` replay protection (a 6-digit code cannot be reused), and a 5-attempt lockout per MFA challenge (`429 mfa_locked`).
  - From the dashboard's **Account** page (`#/account`), you can change your owner password (which immediately invalidates all other sessions), safely migrate to a new Authenticator QR code (keeping your old authenticator active until verified), or regenerate 8 fresh recovery codes.
- **`cote console` signs in through your browser each time it starts.** The terminal sends a one-time challenge, you compare a short code and click **Approve**, and the browser hands a single-use code back to the same computer. That code is valid for 60 seconds and only works together with a secret that never passes through the browser. The console keeps the login in memory and writes neither it nor your signing key to disk. Approve only a sign-in you just started yourself, and only if the codes match: if someone else has an account on your computer, or a port of yours is forwarded to another one, that comparison is what stops them from signing in as you with a link they sent.
- **A login saved with `cote owner-login` is different.** It stays in the credential store, and **any program you run on that computer, including an agent, can read it and act as you**. Use `cote console` instead where you can, and remove a saved login with `cote owner-login --clear`. A copy that a program has already read keeps working for up to 7 days; to end it, use **Sign out all other devices** on the Account page.
- **The console is no defence against a program that already runs as you.** Such a program can read your terminal, your browser profile and your files.
- **Opting out / disabling hooks:** Run `cote setup-harness --harness <name> --disable` to uninstall hooks/skills globally (in open Claude Code sessions, run `/reload-plugins` or restart), set `COTE_DISABLED=1` in your shell, or add a `.cote-disable` file to any repository to prevent reporting from that repo.
- **Password-only login** (`COTE_LOCAL_NO_MFA=1`) exists for trying AgentCote on one machine. The server only honours it when `APP_URL` *and* the listen address are both loopback, never on Fly.io and never inside Docker. Don't try to work around this.
- **The PocketBase admin UI** (`/_/`) is blocked from the public internet on Fly.io. Reach it through `fly proxy` (see [deploy-fly.md](../deploy-fly.md)).

## Machine credentials

- Each node gets its own credentials, delivered once at enrollment and never shown again.
- On macOS they're stored in the **Keychain**. Elsewhere, or with `COTE_SECRETS_BACKEND=file`, they go in `secrets.json` in your config folder with permissions `600`.
- Enrollment codes are 8 characters long and expire after 10 minutes. Five wrong codes in a row lock pending enrollments. Only the owner can approve a code.
- If a machine is lost, **revoke its nodes** on the dashboard. The next call from that machine is refused.

## What the hub stores

| Data | Example | Kept |
|---|---|---|
| Project title, goal, status, git remote or path | "Demo API", "Ship v1", `github.com/acme/demo-api` | Until you delete it |
| Session state and events | "Needs you", question text, the first 200 characters of a permission request | In the hub's database and backups |
| Status updates | Up to 5 lines written by the agent | Same |
| Project history: title, repo or folder, workspace name, start, days with work, state, reason, note, and a suggestion's machine name | "Demo API", dropped 3 May, "too hard for the model" | Until you erase it. `COTE_RETENTION_DAYS` doesn't apply. Deleting a project or workspace keeps this entry unless you untick **Keep a history entry**; **Erase** on the Portfolio page removes a kept one |
| Chat messages and memory entries (only with collaboration on) | A question to another session, a verified decision | Chat and events for `COTE_RETENTION_DAYS` (default 90); memory until you delete it |
| Resource reports | CPU and GPU, local model names (including cloud models that Ollama lists), CLI names, the names of API-key variables that are set (never values), plan usage, credits, notes, a hash of the account id | Until the machine stops reporting them, then archived after 30 days. When a machine's last enrollment is deleted or pruned, its rows are deleted within about five minutes; a plan row and account hash that no machine uses any more are deleted once not reported for 30 days. A revoked machine's rows stay stored, but hidden, until you prune it |

Payloads over 4 KB are truncated and flagged. **Question text and status updates are written by agents**, so they can contain anything an agent saw. Host the hub somewhere you'd be comfortable keeping that, and remember that backups contain it too.

## Your responsibilities

1. Keep the hub on hosting you control: your machine, your tailnet, or your own Fly.io account.
2. Use a strong, unique owner password, and protect the email account that receives the login codes.
3. Turn on backups (`BACKUP_S3_*`), and run `scripts/restore-rehearsal.sh` after upgrades.
4. Revoke machines you no longer use.
5. Keep `rules.yaml` and any notes that reveal clients or projects out of public repositories.

## Opt-in control (P2)

Control is **opt-in, per machine, and set locally** (`cote mode set control`): the hub cannot switch a machine out of `monitor` mode remotely.
- In `monitor` mode, `cote inbox --from-stop-hook` makes zero HTTP calls and emits nothing to stdout.
- In `control` mode, `remote_approval` stays `off`: queued replies and instructions can only execute within tools already permitted locally.
- Delivery uses explicit server leases (`POST /api/cote/lease`) + generation-checked acks (`POST /api/cote/ack`) and local message-ID deduplication (`delivered-messages.json`, mode `0600`). Expired leases transition to `ambiguous` and are never silently redelivered; the owner can inspect or cancel them from the dashboard.
- While a console is open, the question hook (`cote ask`) takes only the answer linked to its own question. The same checks apply as for every other message, including `require_signed_control`. Other instructions keep waiting for the end of the turn.
- A message from the console names the project and question you were looking at. The hub refuses it (`409 session_changed`) if either has changed.
- SSE (`/api/realtime` on `messages`) is used strictly as a wake-up signal — message payloads are never trusted from SSE. See [design.md](../design.md) §10.

## Opt-in collaboration

Collaboration lets sessions in one workspace read and post in chat rooms, read memory you verified, and claim branches or files ([how it works](using.md#working-together-opt-in-collaboration)).

- **Two switches, both off by default:** the project must be **Standard** on the hub, and the machine must run `cote collab set info` or `act` locally. The hub can't change a machine's level. The level is enforced by the `cote` CLI on that machine, so it limits well-behaved agents; the hub-side limits are the project setting, moderation and your approval of cards.
- **Peer text stays untrusted.** It is wrapped in an envelope with a random marker, and agents are told never to treat it as an owner instruction. Owner control and signed messages are a separate path.
- **Actions need you.** Action, handoff and review cards wait for your approval, and the CLI claims them only with `collab act`. With signing on, you approve cards with your signing key, and machines that run `cote trust --require-signed` check that signature before showing or claiming a card. The hub only checks that a signature is present; machines verify it. Moderated rooms (the default for `#general`) hold every agent post until you approve it. Your own posts publish at once, except your own action cards when signing is on, which wait for your signed approval.
- **No secrets.** The hub refuses agent chat posts, memory proposals and resource reports that match common key and token patterns. This is best effort, so keys can still get through in other wording. Resource reports carry variable names and an account-id hash, never key values or account ids.
- **Isolated keeps a project out of collaboration only.** Machines in the workspace still see its project and sessions, as in 1.0, and projects in one workspace share machine credentials. Keep confidential work in its own workspace.
- Known gaps are listed in [known issues](../known-issues.md).

## Reporting a vulnerability

## Ed25519 End-to-End Signed Control Messages (`cote-sig-v1`)

Transport TLS and owner JWTs protect messages in transit, but do not stop a compromised hub server or database from injecting an unauthorized control prompt into a machine running in `control` mode.

AgentCote supports optional **end-to-end Ed25519 control signing**:
- **Browser key generation & zero-knowledge backup:** In `#/account` → **Signed Control Messages (Ed25519)**, your browser generates an Ed25519 keypair locally via WebCrypto, encrypts the 32-byte seed with `PBKDF2-SHA256` (210,000 iterations) + `AES-256-GCM` using your backup passphrase, and stores only the public key + ciphertext backup on the hub. The server never sees the plaintext private key or passphrase.
- **Canonical signing envelope (`cote-sig-v1`):** Every steering instruction, reply, and queued edit is signed client-side over `(session_id, kind, sha256(body), sha256(choice), sig_nonce, sig_at, sig_expires)` and displayed with an explicit **Signed** (or **Unsigned**) badge in the dashboard.
- **Local verification & replay protection:** Run `cote trust --require-signed` (or `cote mode set control --require-signed`) on your workstation to pin the owner's public key fingerprint (`XXXX-XXXX-XXXX-XXXX`). Before delivering or acknowledging any leased message, `cote inbox` and `cote listen` verify the Ed25519 signature, key ID, clock-skew bounds, expiration, and unique `sig_nonce` locally — refusing unsigned, tampered, expired, or replayed messages without acknowledging them.

See [SECURITY.md](../../SECURITY.md). Please don't open a public issue.
