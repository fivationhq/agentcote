# Deploying AgentCote to Fly.io

Run separate Fly apps for **staging** (`<name>-staging`) and **production** (`<name>-prod`), each with its own persistent volume, SMTP sender, and S3 backup bucket/prefix.

Always run `fly deploy` from the **repository root** because `server/Dockerfile` uses a repo-root build context (copying `server/` and `dashboard/` runtime assets).

## 1. Create the Fly app (staging and prod)

Repeat the steps below for `<app>` = `<name>-staging`, then `<name>-prod`:

```bash
# From the repository root:
fly launch --no-deploy --copy-config --config server/fly.toml --name <app>

# Create the persistent SQLite volume (1 GB is plenty for P0):
fly volumes create pb_data --size 1 --app <app>
```

## 2. Configure secrets

SMTP is mandatory before owner setup can complete (owner MFA uses password + email OTP). S3 backup variables enable daily automated backups (14-day retention).

```bash
fly secrets set --app <app> \
  APP_URL="https://<app>.fly.dev" \
  SMTP_HOST="smtp.example.com" \
  SMTP_PORT="587" \
  SMTP_USER="mailer@example.com" \
  SMTP_PASS="<smtp-password>" \
  SMTP_FROM="cote@example.com" \
  BACKUP_S3_ENDPOINT="https://s3.example.com" \
  BACKUP_S3_BUCKET="agentcote-backups" \
  BACKUP_S3_REGION="auto" \
  BACKUP_S3_KEY="<s3-access-key>" \
  BACKUP_S3_SECRET="<s3-secret-key>"
```

## 3. Deploy

```bash
fly deploy --config server/fly.toml --app <app>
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

1. Click **Test SMTP** (calls `GET /api/cote/setup/smtp-check` with `X-Setup-Token`).
2. Create the owner account and optional starter workspaces (for example `Acme`, `Globex`, `Personal`), which consumes the one-time setup token.
3. Sign in at `#/login` with your password and the email OTP code.
4. Add or rename workspaces anytime at `#/workspaces`.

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
