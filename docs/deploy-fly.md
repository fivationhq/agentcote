# Deploying AgentCote to Fly.io

Run separate Fly apps for **staging** (`<name>-staging`) and **production** (`<name>-prod`), each with its own persistent volume and optional S3 backup bucket/prefix.

Always run `fly deploy` from the **repository root** because `server/Dockerfile` uses a repo-root build context (copying `server/` and `dashboard/` runtime assets).

## Prerequisites & requirements

Before running the commands below, make sure you have:

1. **A Fly.io account with billing enabled** (Fly Pay-As-You-Go; estimated ~\$3–\$5/month for one `shared-cpu-1x` 256 MB machine + 1 GB persistent SQLite volume).
2. **The `fly` CLI (`flyctl`) installed and signed in:**
   - macOS: `brew install flyctl`
   - Linux: `curl -L https://fly.io/install.sh | sh`
   - Windows (PowerShell): `pwsh -Command "iwr https://fly.io/install.ps1 -useb | iex"`
   - Sign in and verify: `fly auth login && fly auth whoami`
3. **A globally unique Fly app name** (for example `<your-name>-agentcote-staging`) and an active Fly region (for example `fra` Frankfurt, `lhr` London, or `iad` Virginia; check `fly platform regions`).
4. **An authenticator app** (1Password, Apple Passwords, Google Authenticator, or Authy) for QR-code MFA and a safe place to store the **8 one-time recovery codes** shown at setup. **No SMTP server is required.**
5. **Optional:** S3-compatible bucket credentials (`BACKUP_S3_*`, such as Cloudflare R2 or AWS S3) for automated daily backups, and SMTP (`SMTP_*`) only if you prefer email OTP instead of an authenticator app.

## 1. Create the Fly app (staging and prod)

Repeat the steps below for `<app>` = `<name>-staging`, then `<name>-prod`:

```bash
# From the repository root:
fly launch --no-deploy --copy-config --config server/fly.toml --name <app> --region fra

# Create the persistent SQLite volume (1 GB is plenty for P0):
fly volumes create pb_data --size 1 --region fra --app <app>
```

## 2. Configure secrets

Only `APP_URL` is required when using **Authenticator App (QR code) MFA**:

```bash
fly secrets set --app <app> \
  APP_URL="https://<app>.fly.dev"
```

**Optional — daily S3/R2 backups** (14-day retention):

```bash
fly secrets set --app <app> \
  BACKUP_S3_ENDPOINT="https://s3.example.com" \
  BACKUP_S3_BUCKET="agentcote-backups" \
  BACKUP_S3_REGION="auto" \
  BACKUP_S3_KEY="<s3-access-key>" \
  BACKUP_S3_SECRET="<s3-secret-key>"
```

**Optional — Email OTP via SMTP** (only needed if you choose Email OTP instead of Authenticator QR MFA):

```bash
fly secrets set --app <app> \
  SMTP_HOST="smtp.example.com" \
  SMTP_PORT="587" \
  SMTP_USER="mailer@example.com" \
  SMTP_PASS="<smtp-password>" \
  SMTP_FROM="cote@example.com"
```

## 3. Deploy

```bash
fly deploy --config server/fly.toml --app <app> --primary-region fra .
```

Verify health:

```bash
curl -fsS "https://<app>.fly.dev/api/health"
```

## 4. First-time owner bootstrap

Read the one-time setup link printed on first boot:

```bash
fly logs --app <app> | grep "SETUP LINK:"
```

Open `https://<app>.fly.dev/#/setup/<token>` on your browser or phone:

1. **Authenticator App (QR code — default, zero SMTP):** Scan the QR code (or copy the manual Base32 key) into your authenticator app, enter your email, password, optional starter workspaces (for example `Acme`, `Globex`, `Personal`), and the current 6-digit authenticator code, then submit.
2. **Save your 8 one-time recovery codes** (copy or download `agentcote-recovery-codes.txt` — shown once only) and confirm before continuing.
3. *(Optional alternative — Email OTP):* Switch to the **Email OTP (SMTP)** tab, click **Test SMTP**, and submit.
4. Sign in at `#/login` with your password and your 6-digit authenticator code (or a one-time recovery code / email OTP).
5. Add or rename workspaces anytime at `#/workspaces`.

## 5. Superuser and Admin UI (private tunnel only)

Public edge requests to `/_/`, `/api/collections/_superusers`, `/api/settings`, `/api/backups`, `/api/logs`, and `/api/crons` are blocked with HTTP `403` by `server/pb_hooks/admin_guard.pb.js` whenever `Fly-Forwarded-Port` is present.

To create or rotate a PocketBase superuser:

```bash
fly ssh console --app <app> -C "/pb/pocketbase superuser upsert admin@example.com '<strong-password>' --dir /pb/pb_data"
```

To reach the PocketBase admin UI over a private WireGuard tunnel:

```bash
fly proxy 8090:8080 --app <app>
# Then open http://127.0.0.1:8090/_/ locally
```

## 6. Backups and restore rehearsal

PocketBase runs daily backups (keeping 14) to the configured S3 bucket. Rehearse a restore locally against any downloaded backup archive:

```bash
bash scripts/restore-rehearsal.sh /path/to/backup.zip
```

The script unzips the archive into a temporary directory, boots the pinned PocketBase binary against it, verifies `/api/health` returns `200`, confirms `projects` count > 0, and exits `0` on success.

## 7. Upgrading PocketBase (Story X2)

Follow this sequence for every PocketBase version bump:

1. Update `server/VERSION` and `server/go.mod` to the target version.
2. Verify module integrity and Go checksum database entry:
   ```bash
   cd server && go mod tidy && go mod verify
   curl -fsSL "https://sum.golang.org/lookup/ganigeorgiev.com/pocketbase/pocketbase@<version>"
   ```
3. Record the new pin and sumdb line in `docs/spikes.md`.
4. Run the full server authorization-regression and integration suite:
   ```bash
   cd server && go test -v ./... -count=1
   ```
5. Deploy to staging first:
   ```bash
   fly deploy --config server/fly.toml --app <name>-staging
   ```
6. Download the latest staging backup and verify it with `bash scripts/restore-rehearsal.sh <backup.zip>`.
7. Once staging passes health, login, and restore rehearsal, deploy to production:
   ```bash
   fly deploy --config server/fly.toml --app <name>-prod
   ```
