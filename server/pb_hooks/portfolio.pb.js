/// <reference path="../pb_data/types.d.ts" />

// Covers every way a project is created: cote add, the first event, and the collection API.
onRecordCreate((e) => {
  e.next();
  const portfolio = require(`${__hooks}/lib/portfolio.js`);
  portfolio.guarded(e.app, "adding a project", () => portfolio.attachProject(e.app, e.record));
}, "projects");

// The collection API skips our delete routes. It has no way to ask for history to be kept, so it
// erases, like project/delete and workspace/delete without keep_history.
onRecordDeleteRequest((e) => {
  const p = e.record;
  e.next();
  $app.runInTransaction((txApp) => {
    require(`${__hooks}/lib/portfolio.js`).projectDeleted(
      txApp, require(`${__hooks}/lib/util.js`), p.getString("workspace"), p.getString("key"), p.getString("title"), false
    );
  });
}, "projects");

onRecordDeleteRequest((e) => {
  const id = e.record.id;
  e.next();
  $app.runInTransaction((txApp) => { require(`${__hooks}/lib/portfolio.js`).workspaceDeleted(txApp, id, "", false); });
}, "workspaces");

routerAdd("GET", "/api/cote/portfolio", (e) => {
  require(`${__hooks}/lib/util.js`).ownerOrDeny(e);
  const year = String(e.request.url.query().get("year") || "").trim();
  if (year && !/^\d{4}$/.test(year)) return e.json(400, { error: "invalid_year" });
  return e.json(200, require(`${__hooks}/lib/portfolio.js`).buildPortfolio($app, year, Date.now()));
});

routerAdd("POST", "/api/cote/portfolio/state", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);
  const body = e.requestInfo().body || {};
  let r;
  $app.runInTransaction((txApp) => { r = require(`${__hooks}/lib/portfolio.js`).changeState(txApp, util, body); });
  if (r.status === 200) util.writeAudit($app, "portfolio.state", util.actorLabel(e), String(body.id), `action=${body.action}`);
  return e.json(r.status, r.body);
});

routerAdd("POST", "/api/cote/portfolio/edit", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);
  const body = e.requestInfo().body || {};
  let r;
  $app.runInTransaction((txApp) => { r = require(`${__hooks}/lib/portfolio.js`).editItem(txApp, util, body); });
  if (r.status === 200) util.writeAudit($app, "portfolio.edit", util.actorLabel(e), String(body.id), "");
  return e.json(r.status, r.body);
});

routerAdd("POST", "/api/cote/portfolio/propose", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  const node = util.nodeOrDeny(e);
  const body = e.requestInfo().body || {};
  let r;
  $app.runInTransaction((txApp) => { r = require(`${__hooks}/lib/portfolio.js`).propose(txApp, util, node, body); });
  if (r.status === 200) util.writeAudit($app, "portfolio.propose", util.actorLabel(e), node.id, `state=${body.state}`);
  return e.json(r.status, r.body);
});

routerAdd("POST", "/api/cote/portfolio/join", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);
  const body = e.requestInfo().body || {};
  let r;
  $app.runInTransaction((txApp) => { r = require(`${__hooks}/lib/portfolio.js`).join(txApp, util, body); });
  if (r.status === 200) util.writeAudit($app, "portfolio.join", util.actorLabel(e), String(body.into), `from=${body.from}`);
  return e.json(r.status, r.body);
});

routerAdd("POST", "/api/cote/portfolio/split", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);
  const body = e.requestInfo().body || {};
  let r;
  $app.runInTransaction((txApp) => { r = require(`${__hooks}/lib/portfolio.js`).split(txApp, body); });
  if (r.status === 200) util.writeAudit($app, "portfolio.split", util.actorLabel(e), String(body.id), `new=${r.body.id}`);
  return e.json(r.status, r.body);
});

routerAdd("POST", "/api/cote/portfolio/erase", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);
  const body = e.requestInfo().body || {};
  let r;
  $app.runInTransaction((txApp) => { r = require(`${__hooks}/lib/portfolio.js`).erase(txApp, body); });
  if (r.status === 200) util.writeAudit($app, "portfolio.erase", util.actorLabel(e), String(body.id), "");
  return e.json(r.status, r.body);
});
