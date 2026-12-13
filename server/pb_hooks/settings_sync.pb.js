/// <reference path="../pb_data/types.d.ts" />

// PocketBase v0.43.1 excludes OnServe from JSVM (plugins/jsvm/binds.go);
// sync env-driven settings onBootstrap after e.next() initializes DB & settings.
onBootstrap((e) => {
  e.next();

  const settings = $app.settings();
  let changed = false;

  const appURL = $os.getenv("APP_URL");
  if (appURL && settings.meta.appURL !== appURL) {
    settings.meta.appURL = appURL;
    changed = true;
  }

  const smtpHost = $os.getenv("SMTP_HOST");
  if (smtpHost) {
    const smtpPort = parseInt($os.getenv("SMTP_PORT") || "587", 10);
    const smtpUser = $os.getenv("SMTP_USER");
    const smtpPass = $os.getenv("SMTP_PASS");
    const smtpFrom = $os.getenv("SMTP_FROM");
    settings.smtp.enabled = true;
    settings.smtp.host = smtpHost;
    settings.smtp.port = smtpPort;
    settings.smtp.username = smtpUser;
    settings.smtp.password = smtpPass;
    settings.smtp.tls = smtpPort === 465;
    if (smtpFrom) {
      settings.meta.senderAddress = smtpFrom;
    }
    changed = true;
  }

  const s3Endpoint = $os.getenv("BACKUP_S3_ENDPOINT");
  const s3Bucket = $os.getenv("BACKUP_S3_BUCKET");
  const s3Region = $os.getenv("BACKUP_S3_REGION");
  const s3Key = $os.getenv("BACKUP_S3_KEY");
  const s3Secret = $os.getenv("BACKUP_S3_SECRET");
  if (s3Endpoint && s3Bucket && s3Region && s3Key && s3Secret) {
    settings.backups.s3.enabled = true;
    settings.backups.s3.endpoint = s3Endpoint;
    settings.backups.s3.bucket = s3Bucket;
    settings.backups.s3.region = s3Region;
    settings.backups.s3.accessKey = s3Key;
    settings.backups.s3.secret = s3Secret;
    changed = true;
  }

  if (changed) {
    $app.save(settings);
  }
});
