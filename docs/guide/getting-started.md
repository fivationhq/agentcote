# Getting started

This guide takes you from nothing to a live board with your first project on it, in about 15 minutes. You will:

1. Run the hub somewhere your machines can reach.
2. Create your owner account and workspaces.
3. Install the `cote` CLI on each machine.
4. Connect each machine and register a project.

If something fails along the way, see [Troubleshooting](troubleshooting.md).

## 1. Choose where the hub runs

| Option | Best for | Reachable from | Owner login | Needs |
|---|---|---|---|---|
| [A. Native binary](#option-a-try-it-on-this-machine) | Trying it out | This machine only | Password | Go 1.27+ |
| [B. Docker Compose](#option-b-docker-compose) | An always-on Mac or home server | This machine (or your own reverse proxy) | Password + Authenticator QR (or email OTP) | Docker, authenticator app |
| [C. Docker behind Tailscale](#option-c-docker-behind-tailscale) | Several machines, no open ports | Your tailnet | Password + Authenticator QR (or email OTP) | Docker, Tailscale, authenticator app |
| [D. Fly.io](../deploy-fly.md) | Public HTTPS, automatic backups | Anywhere | Password + Authenticator QR (or email OTP) | Fly account + `flyctl`, authenticator app (S3/SMTP optional) |

**Second-factor login (MFA):** whenever the hub is reachable from more than this one machine, owner login requires a second factor. The default is an **Authenticator App (QR code, RFC 6238 TOTP)** with **8 one-time recovery codes** — no SMTP server required. Email OTP via SMTP remains available as an optional alternative.

### Option A: try it on this machine

From a clone of the repository:

```bash
cd server && go build -o bin/pocketbase . && cd ..
APP_URL=http://127.0.0.1:8090 COTE_LOCAL_NO_MFA=1 \
  ./server/bin/pocketbase serve --http 127.0.0.1:8090 \
    --dir server/pb_data --migrationsDir server/pb_migrations \
    --hooksDir server/pb_hooks --publicDir server/pb_public
```

`COTE_LOCAL_NO_MFA=1` allows a password-only owner login. The server ignores it unless **both** `APP_URL` and the `--http` address are loopback (`127.0.0.1`, `localhost` or `[::1]`), and it is always ignored on Fly.io. If you later expose the hub, email-code login switches back on by itself.

### Option B: Docker Compose

1. *(Optional)* Open `docker-compose.yml` to configure `BACKUP_S3_*` for daily backups (or `SMTP_*` if you prefer email OTP over an authenticator app).
2. Start it:

   ```bash
   docker compose up -d --build
   docker compose logs agentcote | grep "SETUP LINK:"
   curl -fsS http://127.0.0.1:8090/api/health
   ```

The container listens on `127.0.0.1:8090` only. Inside Docker the server always requires MFA (Authenticator QR or email OTP), because inside a container the server can't confirm it's private.

To use it from other machines without Tailscale, put it behind an HTTPS reverse proxy (for example Caddy or a Cloudflare Tunnel) and set `APP_URL` to the public address.

### Option C: Docker behind Tailscale

The hub joins your tailnet as a machine named `agentcote` and opens no public ports.

```bash
# 1. Fill in SMTP_* in docker-compose.yml.
# 2. Create a Tailscale auth key in the Tailscale admin console.
TS_AUTHKEY="tskey-auth-…" \
APP_URL="http://agentcote.<your-tailnet>.ts.net:8080" \
docker compose -f docker-compose.yml -f docker-compose.tailscale.yml up -d --build
```

Traffic between your machines is encrypted by Tailscale (WireGuard), so plain `http://` inside the tailnet is acceptable. If you want an `https://` address, add `tailscale serve` (or a `TS_SERVE_CONFIG`) to the sidecar yourself, then set `APP_URL` to that address.

### Option D: Fly.io

**Requirements:** a Fly.io account with billing enabled (~\$3–\$5/month for one 256 MB VM + 1 GB volume), the `fly` CLI (`flyctl`) signed in (`fly auth login`), a globally unique app name & region, and an authenticator app (no SMTP needed; S3 backups optional). Always run `fly` commands from the repository root.

Follow the full step-by-step walkthrough in [deploy-fly.md](../deploy-fly.md).

## 2. Create your owner account

The first time the hub starts, it prints a one-time link:

```
SETUP LINK: http://127.0.0.1:8090/#/setup/<one-time-token>
```

Open it, then:

1. Enter your email and a strong password.
2. Name your **workspaces**: one per client, team or area of life, for example `Acme`, `Globex` and `Personal`. You can add more later.
3. For remote deployments (Docker, Tailscale, Fly.io), choose your MFA method:
   - **Authenticator App (QR code — default, zero SMTP):** scan the QR code (or copy the manual Base32 key), enter the 6-digit code to verify, submit, and **save or download the 8 one-time recovery codes** (shown once only).
   - **Email OTP (SMTP):** click **Test SMTP** first to verify mail delivery before submitting setup.

The link works once. After an owner exists, it's refused.

## 3. Install the CLI on each machine

| Platform | Command |
|---|---|
| macOS / Linux (Homebrew) | `brew install fivationhq/tap/cote` |
| Debian / Ubuntu (`.deb`) | Download from Releases, then `sudo apt install ./cote_*.deb` |
| Fedora / RHEL (`.rpm`) | Download from Releases, then `sudo dnf install ./cote_*.rpm` |
| Alpine (`.apk`) | Download from Releases, then `sudo apk add --allow-untrusted ./cote_*.apk` |
| macOS / Linux (`install.sh`) | `curl -fsSL https://github.com/fivationhq/agentcote/releases/latest/download/install.sh \| sh` |
| Windows PowerShell (`install.ps1`) | `irm https://github.com/fivationhq/agentcote/releases/latest/download/install.ps1 \| iex` |
| From source | `mkdir -p ~/.local/bin && (cd cli && go build -o ~/.local/bin/cote ./cmd/cote)` |

The scripts check the download against the release's `SHA256SUMS` and stop on a mismatch. `install.sh` accepts `--version vX.Y.Z` and `--prefix <dir>`. Check the install with `cote --version`.

## 4. Setting up agent skills & plugins

`cote init` runs this step for you, or you can run `cote setup-harness` directly:

- **Claude Code:** `cote setup-harness --harness claude-code` — registers the embedded plugin `agentcote@agentcote-local` (monitor-only hooks + `project-ops` skill). In any already-open Claude Code session, run `/reload-plugins` (or restart Claude Code) so the hooks load.
- **Antigravity:** `cote setup-harness --harness antigravity` — installs `~/.agents/skills/project-ops/SKILL.md`.
- **Codex:** `cote setup-harness --harness codex` — installs `~/.agents/skills/project-ops/SKILL.md`.
- **All harnesses at once:** `cote setup-harness --harness all`.
- **Disable or opt out:** run `cote setup-harness --harness <name> --disable` to remove a harness integration globally, set `COTE_DISABLED=1` for a single shell/session, or place a `.cote-disable` file in any repo to opt that repository out of reporting.

## 5. Connect a machine

Run this once per machine **and harness**:

```bash
cote init --url http://127.0.0.1:8090 --harness claude-code
```

`cote init`:

1. saves the hub URL (profile `prod`), in monitor-only mode;
2. creates a starter `rules.yaml` if you don't have one;
3. prints an 8-character code and a link (`<url>/#/enroll`);
4. installs the harness integration: the Claude Code plugin, or the `project-ops` skill for Codex and Antigravity.

Open the link on your phone or laptop, check the code, **tick the workspaces this machine may report to**, and approve. The CLI collects its credentials once and stores them in the macOS Keychain, or elsewhere in a private file (mode 600).

The code expires after 10 minutes. Five wrong codes in a row lock pending enrollments.

## 6. Register a project

In the project folder:

```bash
cote add --title "Demo API" --goal "Ship the v1 endpoints" --status "Writing tests"
```

The project's workspace comes from your [rules](using.md#workspace-rules). If no rule matches, `cote add` asks you. To register many repos at once:

```bash
cote scan ~/code            # shows each repo and the workspace it would go to
cote scan --register ~/code # registers them
```

Now start a session in that folder. It appears on the board as **Working**, moves to **Needs you** when it asks a question, and to **Idle** when the turn ends.

## Next

- Moving from a local trial to Docker, Tailscale, or Fly.io? Run `cote reset --yes` (or `cote reset --keep-rules --yes`) to clear local CLI config and Keychain credentials cleanly before running `cote init --url https://…`
- [Using AgentCote](using.md): workspaces, states, status updates and the dashboard
- [Security and privacy](security.md): what the hub can and can't do
- [CLI reference](../reference/cli.md)
