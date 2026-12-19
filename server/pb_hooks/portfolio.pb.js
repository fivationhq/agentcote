/// <reference path="../pb_data/types.d.ts" />

// Covers every way a project is created: cote add, the first event, and the collection API.
onRecordCreate((e) => {
  e.next();
  require(`${__hooks}/lib/portfolio.js`).attachProject(e.app, e.record);
}, "projects");

routerAdd("GET", "/api/cote/portfolio", (e) => {
  require(`${__hooks}/lib/util.js`).ownerOrDeny(e);
  const year = String(e.request.url.query().get("year") || "").trim();
  if (year && !/^\d{4}$/.test(year)) return e.json(400, { error: "invalid_year" });
  return e.json(200, require(`${__hooks}/lib/portfolio.js`).buildPortfolio($app, year, Date.now()));
});
