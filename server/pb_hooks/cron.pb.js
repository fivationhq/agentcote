/// <reference path="../pb_data/types.d.ts" />

cronAdd("stale", "*/5 * * * *", () => {
  const util = require(`${__hooks}/lib/util.js`);
  const cronLib = require(`${__hooks}/lib/cron.js`);
  cronLib.runStaleAndMaintenance($app, util);
});

cronAdd("retention", "0 3 * * *", () => {
  const cronLib = require(`${__hooks}/lib/cron.js`);
  cronLib.runRetention($app);
});

if ($os.getenv("COTE_TEST") === "1" || $os.getenv("HUB_TEST") === "1") {
  routerAdd("POST", "/api/cote/test/run-cron", (e) => {
    const util = require(`${__hooks}/lib/util.js`);
    const cronLib = require(`${__hooks}/lib/cron.js`);
    const maint = cronLib.runStaleAndMaintenance($app, util);
    const resp = {
      ok: true,
      staled: maint.staled,
      cleaned_enrollments: maint.cleaned,
    };

    const rawRetention = $os.getenv("COTE_RETENTION_DAYS");
    if (rawRetention !== undefined && rawRetention !== null && String(rawRetention).trim() !== "") {
      resp.pruned = cronLib.runRetention($app);
    }

    return e.json(200, resp);
  });
}
