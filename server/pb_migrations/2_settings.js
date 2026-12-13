/// <reference path="../pb_data/types.d.ts" />

migrate((app) => {
  // Token TTLs
  const nodes = app.findCollectionByNameOrId("nodes");
  nodes.authToken.duration = 3600;
  app.save(nodes);

  const users = app.findCollectionByNameOrId("users");
  users.authToken.duration = 86400;
  app.save(users);

  // App settings: rate limits, daily backups, optional S3 and SMTP from env
  const settings = app.settings();

  settings.meta.appName = "AgentCote";
  const appURL = $os.getenv("APP_URL");
  if (appURL) {
    settings.meta.appURL = appURL;
  }

  settings.rateLimits.enabled = true;
  settings.rateLimits.rules = [
    { label: "*:auth", audience: "", duration: 10, maxRequests: 30 },
    { label: "*:create", audience: "", duration: 10, maxRequests: 60 },
    { label: "/api/", audience: "", duration: 10, maxRequests: 600 },
  ];

  settings.backups.cron = "0 3 * * *";
  settings.backups.cronMaxKeep = 14;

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
  }

  app.save(settings);
}, (app) => {
  // Settings rollback is a no-op
});
