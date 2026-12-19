/// <reference path="../pb_data/types.d.ts" />

// Stage 1 resource inventory: turns one node's merged node_resources into first-class
// `resources` records plus per-node `resource_access` evidence.
// Access evidence is written only for the reporting node and only for items it reports.

const FP_RE = /^[0-9a-f]{16}$/;
const MAX_TEXT = 4000;

function resourceKey(kind, ctx) {
  const P = ctx.installation ? `machine:${ctx.installation}` : `node:${ctx.nodeId}`;
  switch (kind) {
    case "hardware": return `${P}/hardware`;
    case "local_model": return `${P}/model:${ctx.runtime}:${ctx.name}`;
    case "cloud_cli": return `${P}/cli:${ctx.name}`;
    case "api": return `${P}/api:${ctx.provider}`;
    case "plan":
      return FP_RE.test(ctx.fingerprint || "") ? `account:${ctx.name}:${ctx.fingerprint}` : `node:${ctx.nodeId}/plan:${ctx.name}`;
    case "credit":
      return FP_RE.test(ctx.fingerprint || "") ? `account:${ctx.name}:${ctx.fingerprint}` : `node:${ctx.nodeId}/credit:${ctx.name}`;
  }
  return "";
}

function parseTime(s, fallback) {
  const t = Date.parse(String(s || "").replace(" ", "T"));
  return isNaN(t) ? fallback : t;
}

function cap(s) {
  const util = require(`${__hooks}/lib/util.js`);
  return util.sliceUTF8(String(s || "").trim(), MAX_TEXT);
}

// Desired resources for one node, built from its merged report state.
// Only sections present in this request's body are planned; quota and session entries are
// further limited to the ones named in the body (the merged state also holds older entries).
function planItems(node, merged, body, installation) {
  const util = require(`${__hooks}/lib/util.js`);
  const nodeId = node.id;
  const present = {};
  const inBody = (arr, f) => {
    const set = {};
    for (const x of arr) if (x) set[f(x)] = true;
    return set;
  };
  const out = [];
  const add = (kind, ctx, label, details, extra) => {
    const key = resourceKey(kind, Object.assign({ installation, nodeId }, ctx));
    out.push(Object.assign({ key, kind, label: cap(label), name: cap(ctx.name || ctx.provider || ""), details }, extra || {}));
  };
  const machineScope = installation ? "machine" : "node";

  if (body.hardware !== undefined && typeof body.hardware === "object") present.hardware = true;
  if (Array.isArray(body.local_models)) present.local_model = true;
  if (Array.isArray(body.cloud_tools)) present.cloud_cli = true;
  if (Array.isArray(body.api_access)) present.api = true;
  if (Array.isArray(body.quotas)) present.plan = true;
  if (Array.isArray(body.session_items)) present.credit = true;
  const qIn = inBody(Array.isArray(body.quotas) ? body.quotas : [], (q) => util.sliceUTF8(String(q.harness || "").trim(), 60).toLowerCase());
  const sIn = inBody(Array.isArray(body.session_items) ? body.session_items : [], (it) =>
    `${String(it.category || "other").trim().toLowerCase()}\0${util.sliceUTF8(String(it.name || "").trim(), 80).toLowerCase()}`);

  if (present.hardware && merged.hardware && typeof merged.hardware === "object") {
    add("hardware", {}, node.getString("machine") || "hardware", merged.hardware, { scope: machineScope });
  }
  for (const m of present.local_model ? merged.local_models || [] : []) {
    if (!m || !m.name) continue;
    const runtime = String(m.runtime || "other");
    add("local_model", { runtime, name: String(m.name) }, String(m.name), m, {
      scope: machineScope, inUse: Boolean(m.loaded),
    });
  }
  for (const c of present.cloud_cli ? merged.cloud_tools || [] : []) {
    if (!c || !c.name || !c.available) continue;
    add("cloud_cli", { name: String(c.name) }, String(c.name), c, { scope: machineScope });
  }
  for (const a of present.api ? merged.api_access || [] : []) {
    if (!a || !a.provider || !a.configured) continue;
    add("api", { provider: String(a.provider) }, String(a.provider), { provider: a.provider, env_var: a.env_var || "" }, { scope: machineScope });
  }
  const scopeOf = (fp) => (FP_RE.test(fp || "") ? "account" : "node");
  for (const q of present.plan ? merged.quotas || [] : []) {
    if (!q || !q.harness || !qIn[String(q.harness).toLowerCase()]) continue;
    const fp = q.account_fingerprint || "";
    add("plan", { name: String(q.harness).toLowerCase(), fingerprint: fp }, `${q.harness}${q.plan ? " " + q.plan : ""}`,
      { plan: q.plan || "", note: q.note || "", source: q.source || "" },
      { scope: scopeOf(fp), q, limitText: q.plan ? cap(q.plan) : undefined, credits: q.credits ? cap(q.credits) : undefined });
  }
  for (const s of present.credit ? merged.session_items || [] : []) {
    if (!s || !s.name) continue;
    const cat = String(s.category || "other").trim().toLowerCase();
    if (!sIn[`${cat}\0${String(s.name).toLowerCase()}`]) continue;
    const fp = s.account_fingerprint || "";
    add("credit", { name: String(s.name).toLowerCase(), fingerprint: fp }, String(s.name),
      { category: cat, note: s.note || "", source: s.source || "", status: s.status || "" },
      { scope: scopeOf(fp), q: s, inUse: Boolean(s.in_use), credits: s.credits ? cap(s.credits) : undefined });
  }
  return { items: out, present };
}

function computeStatus(rec, it) {
  if (rec.getBool("remaining_known") && rec.getFloat("remaining_pct") === 0) return "exhausted";
  if (it.inUse) return "in_use";
  if (it.kind === "plan" || it.kind === "credit") return rec.getBool("remaining_known") ? "available" : "unknown";
  return "available";
}

function upsertMachinePolicy(txApp, installation, mp, nowIso) {
  if (!installation || !mp || typeof mp !== "object") return;
  const oneOf = (v, list, d) => (list.includes(v) ? v : d);
  let rows = txApp.findRecordsByFilter("machine_policy", "installation = {:i}", "", 1, 0, { i: installation });
  let rec = rows && rows.length ? rows[0] : new Record(txApp.findCollectionByNameOrId("machine_policy"));
  rec.set("installation", installation);
  rec.set("collab_ceiling", oneOf(mp.collab_ceiling, ["off", "info", "act"], "off"));
  rec.set("remote_collab_change", oneOf(mp.remote_collab_change, ["never", "confirm", "direct"], "confirm"));
  const allowed = (Array.isArray(mp.auto_allowed) ? mp.auto_allowed : []).slice(0, 50).map(cap).filter((x) => x);
  rec.set("auto_allowed", allowed);
  rec.set("require_signed", Boolean(mp.require_signed));
  rec.set("reported_at", nowIso);
  txApp.save(rec);
}

// Call inside the report transaction. Throws "secret_rejected" (rolling the transaction back)
// if any stored node-supplied text matches a secret pattern.
function upsertFromReport(txApp, node, merged, body, machinePolicy, nowIso) {
  const util = require(`${__hooks}/lib/util.js`);
  const installation = node.getString("installation");
  const nowMs = Date.parse(nowIso);
  const plan = planItems(node, merged, body, installation);
  const items = plan.items;
  if (util.hasSecretPattern(items) || util.hasSecretPattern(machinePolicy)) throw new Error("secret_rejected");

  const resCol = txApp.findCollectionByNameOrId("resources");
  const accCol = txApp.findCollectionByNameOrId("resource_access");
  const wanted = {};
  let upserted = 0;
  let accessRemoved = 0;

  for (const it of items) {
    if (wanted[it.key]) continue;
    let rec;
    const found = txApp.findRecordsByFilter("resources", "key = {:k}", "", 1, 0, { k: it.key });
    const isNew = !(found && found.length);
    if (isNew) {
      rec = new Record(resCol);
      rec.set("key", it.key);
      rec.set("kind", it.kind);
      rec.set("hub_approval", "inherit");
      rec.set("refresh_interval_min", 60);
      rec.set("first_seen", nowIso);
      rec.set("remaining_pct", 0);
      rec.set("remaining_known", false);
      rec.set("value_source", "reported");
    } else {
      rec = found[0];
    }
    rec.set("scope", it.scope);
    rec.set("installation", it.scope === "machine" ? installation : "");
    rec.set("label", it.label);
    rec.set("name", it.name);
    rec.set("details", it.details);
    rec.set("last_seen", nowIso);
    rec.set("archived", false);
    if (it.limitText !== undefined) rec.set("limit_text", it.limitText);
    if (it.credits !== undefined) rec.set("credits", it.credits);

    const q = it.q;
    if (q) {
      const t = nowMs; // server time only; node-supplied updated_at is never trusted
      if (q.reset_at && !isNaN(Date.parse(q.reset_at))) rec.set("reset_at", q.reset_at);
      if (q.refresh_interval_min && isNew) rec.set("refresh_interval_min", q.refresh_interval_min);
      const hasPct = q.remaining_pct !== undefined && q.remaining_pct !== null;
      const ownerHeld = rec.getString("value_source") === "owner";
      if (hasPct && (!ownerHeld || parseTime(rec.getString("value_updated_at"), 0) < t)) {
        rec.set("remaining_pct", q.remaining_pct);
        rec.set("remaining_known", true);
        rec.set("value_source", "reported");
        rec.set("value_updated_at", new Date(t).toISOString());
      }
    }
    rec.set("status", computeStatus(rec, it));
    txApp.save(rec);
    wanted[it.key] = rec.id;
    upserted++;
  }

  // This node's own evidence only, per section present in the body: refresh listed items,
  // drop this node's rows for that section's items no longer listed. Omitted sections are untouched.
  const rmItem = body.remove_session_item;
  const rm = rmItem && typeof rmItem === "object" ? cap(String(rmItem.name || "").toLowerCase()) : "";
  const have = txApp.findRecordsByFilter("resource_access", "node = {:n}", "", 2000, 0, { n: node.id }) || [];
  const haveByRes = {};
  for (const a of have) haveByRes[a.getString("resource")] = a;
  // A node has one plan per harness: reporting a plan (new account or none) replaces its other plans for that harness.
  const planHarness = (key) => { const m = /^account:([^:]+):|\/plan:(.+)$/.exec(key || ""); return m ? (m[1] || m[2]).toLowerCase() : ""; };
  const reportedPlanHarness = Object.create(null); // keys come from reports: no prototype hits
  for (const it of plan.items) if (it.kind === "plan") reportedPlanHarness[planHarness(it.key)] = true;
  const wantedIds = {};
  for (const k of Object.keys(wanted)) {
    wantedIds[wanted[k]] = true;
    let a = haveByRes[wanted[k]];
    if (!a) {
      a = new Record(accCol);
      a.set("resource", wanted[k]);
      a.set("node", node.id);
    }
    a.set("last_reported", nowIso);
    txApp.save(a);
  }
  for (const a of have) {
    const rid = a.getString("resource");
    if (wantedIds[rid]) continue;
    let r = null;
    try { r = txApp.findRecordById("resources", rid); } catch (_) { /* gone */ }
    // quotas/session_items are additive (the route merges them): only an explicit removal drops those rows.
    const k = r ? r.getString("kind") : "";
    const replaced = k === "hardware" || k === "local_model" || k === "cloud_cli" || k === "api";
    const removedCredit = k === "credit" && rm && r.getString("name") === rm;
    const replacedPlan = k === "plan" && reportedPlanHarness[planHarness(r.getString("key"))];
    if (r && ((replaced && plan.present[k]) || removedCredit || replacedPlan)) {
      txApp.delete(a);
      accessRemoved++;
    }
  }

  upsertMachinePolicy(txApp, installation, machinePolicy, nowIso);
  return { upserted, accessKept: Object.keys(wanted).length, accessRemoved };
}

const PAGE = 500;

// Every record matching a filter, paged so no read is silently truncated.
function findAll(app, coll, filter, sort, params) {
  const out = [];
  for (let off = 0; ; off += PAGE) {
    const rows = app.findRecordsByFilter(coll, filter, sort, PAGE, off, params || {}) || [];
    for (const r of rows) out.push(r);
    if (rows.length < PAGE) return out;
  }
}

function jsonField(rec, name) {
  try {
    const raw = rec.getString(name);
    return raw ? JSON.parse(raw) : null;
  } catch (_) {
    return null;
  }
}

const nodeOfKey = (r) => (r.getString("key").match(/^node:([^/]+)\//) || [])[1] || "";

// Tests whether a resource still belongs to one of the given nodes (by id): one of them reported it,
// or it is a row of their machine. `reported` is keyed by resource id.
function liveTest(nodes, reported) {
  const insts = {};
  for (const id of Object.keys(nodes)) insts[nodes[id].getString("installation")] = true;
  return (r) => Boolean(reported[r.id] || (r.getString("installation") && insts[r.getString("installation")]) || nodes[nodeOfKey(r)]);
}

// Read model for GET /api/cote/security/overview. Read-only; mirrors the signing endpoint's "enabled" rule.
function buildSecurityOverview(app, ownerId) {
  const wsName = {};
  for (const w of findAll(app, "workspaces", "id != ''", "name")) wsName[w.id] = w.getString("name");
  const byInst = {};
  const labelOf = {};
  for (const n of findAll(app, "nodes", "revoked = false", "machine")) {
    const inst = n.getString("installation");
    if (!inst) continue;
    if (!labelOf[inst]) labelOf[inst] = n.getString("label") || n.getString("machine");
    (byInst[inst] = byInst[inst] || []).push({
      harness: n.getString("harness"),
      workspace_name: wsName[n.getString("workspace")] || "",
      cli_version: n.getString("cli_version"),
      mode_cap: n.getString("mode_cap"),
    });
  }
  const machines = findAll(app, "machine_policy", "id != ''", "label").filter((m) => byInst[m.getString("installation")]).map((m) => ({
    installation: m.getString("installation"),
    label: labelOf[m.getString("installation")] || m.getString("installation").slice(0, 8),
    collab_ceiling: m.getString("collab_ceiling"),
    remote_collab_change: m.getString("remote_collab_change"),
    require_signed: m.getBool("require_signed"),
    auto_allowed: jsonField(m, "auto_allowed") || [],
    reported_at: m.getString("reported_at"),
    nodes: byInst[m.getString("installation")] || [],
  }));
  const hp = findAll(app, "hub_policy", "id != ''", "")[0];
  const keys = app.findRecordsByFilter("signing_keys", "user = {:uid}", "", 1, 0, { uid: ownerId }) || [];
  return {
    hub: {
      default_mode: hp ? hp.getString("default_mode") || "manual" : "manual",
      paused: hp ? hp.getBool("paused") : false,
      signing: { enabled: keys.length > 0, key_id: keys.length > 0 ? keys[0].getString("key_id") : "" },
    },
    machines: machines,
    projects: findAll(app, "projects", "id != ''", "title").map((p) => ({
      title: p.getString("title"),
      workspace_name: wsName[p.getString("workspace")] || "",
      sensitivity: p.getString("sensitivity") === "standard" ? "standard" : "isolated",
    })),
  };
}

const VALUE_FIELDS = ["remaining_pct", "remaining_known", "reset_at", "limit_text", "credits", "status",
  "value_source", "value_updated_at", "value_updated_by", "refresh_interval_min"];

// Read model for GET /api/cote/resources. Display only: grouping and merging never grant access.
function buildInventory(app, q) {
  const now = Date.now();
  const wsName = {};
  for (const w of findAll(app, "workspaces", "id != ''", "name")) wsName[w.id] = w.getString("name");
  const nodes = {};
  for (const n of findAll(app, "nodes", "revoked = false", "machine")) nodes[n.id] = n;
  const access = {};
  for (const a of findAll(app, "resource_access", "id != ''", "")) {
    const nid = a.getString("node");
    if (!nodes[nid]) continue;
    (access[a.getString("resource")] = access[a.getString("resource")] || []).push(nid);
  }
  const projTitle = {};
  const sessByNode = {};
  for (const s of findAll(app, "sessions", 'state != "ended"', "-last_event_at")) {
    const nid = s.getString("node");
    if (!nodes[nid]) continue;
    const pid = s.getString("project");
    if (!(pid in projTitle)) {
      try { projTitle[pid] = app.findRecordById("projects", pid).getString("title"); } catch (_) { projTitle[pid] = ""; }
    }
    (sessByNode[nid] = sessByNode[nid] || []).push({
      session_id: s.id,
      project_title: projTitle[pid],
      harness: nodes[nid].getString("harness"),
      workspace_name: wsName[nodes[nid].getString("workspace")] || "",
      state: s.getString("state"),
    });
  }

  const all = findAll(app, "resources", q.gone ? "id != ''" : "archived = false", "kind,label");
  const byId = {};
  for (const r of all) byId[r.id] = r;
  // Follow merged_into to the end of the chain; a loop or a missing target leaves the row standalone.
  const rootOf = (r) => {
    let cur = r;
    for (let i = 0; i < 20; i++) {
      const t = cur.getString("merged_into");
      if (!t) return cur;
      if (!byId[t] || byId[t].id === r.id) return r;
      cur = byId[t];
    }
    return r;
  };
  const live = liveTest(nodes, access);
  const members = {};
  for (const r of all) {
    const root = rootOf(r);
    (members[root.id] = members[root.id] || []).push(r);
  }

  const wantWs = q.workspace, wantH = q.harness, wantM = String(q.machine || "").toLowerCase(), wantQ = String(q.q || "").toLowerCase();
  const nodeLabel = (n) => n.getString("label") || n.getString("machine");
  const groups = {};
  const accounts = [];
  for (const id of Object.keys(members)) {
    const target = byId[id];
    const recs = members[id];
    const gone = !recs.some(live); // no active machine has it any more (deleted or revoked)
    if (gone && !q.gone) continue;
    const nodeIds = {};
    for (const m of recs) for (const nid of access[m.id] || []) nodeIds[nid] = true;
    const nids = Object.keys(nodeIds);
    // A value that a machine reported stops counting when the machine is gone; an owner's edit stays.
    const current = gone ? recs : recs.filter((m) => live(m) || m.getString("value_source") === "owner");
    let win = current.includes(target) ? target : current[0];
    for (const m of current) if (parseTime(m.getString("value_updated_at"), 0) > parseTime(win.getString("value_updated_at"), 0)) win = m;

    const details = jsonField(target, "details");
    // Ollama also lists models it runs in its cloud: stored with the local ones, shown as their own kind.
    const kind = target.getString("kind") === "local_model" && details && details.hosted === true ? "hosted_model" : target.getString("kind");
    const scope = target.getString("scope");
    let gKey = "";
    if (scope === "machine") gKey = target.getString("installation");
    else if (scope === "node") {
      const nid = nodeOfKey(target);
      gKey = nodes[nid] && nodes[nid].getString("installation") ? nodes[nid].getString("installation") : `node:${nid}`;
    }
    const gNodes = gKey ? Object.values(nodes).filter((n) => (gKey.startsWith("node:") ? `node:${n.id}` === gKey : n.getString("installation") === gKey)) : [];
    const gLabel = gNodes.length ? nodeLabel(gNodes[0]) : gKey.slice(0, 8);

    if (q.kind && kind !== q.kind) continue;
    if (q.status && win.getString("status") !== q.status) continue;
    if (wantQ && !(target.getString("name") + "\n" + target.getString("label")).toLowerCase().includes(wantQ)) continue;
    if (wantWs && !nids.some((n) => nodes[n].getString("workspace") === wantWs || wsName[nodes[n].getString("workspace")] === wantWs)) continue;
    if (wantH && !nids.some((n) => nodes[n].getString("harness") === wantH)) continue;
    if (wantM) {
      const hit = (inst, label) => String(inst).toLowerCase() === wantM || String(label).toLowerCase() === wantM;
      const ok = (gKey && hit(gKey, gLabel)) || nids.some((n) => hit(nodes[n].getString("installation"), nodeLabel(nodes[n])));
      if (!ok) continue;
    }

    const item = {
      id: target.id, key: target.getString("key"), kind, scope,
      installation: target.getString("installation"), label: target.getString("label"), name: target.getString("name"),
      details, hub_approval: target.getString("hub_approval"),
      merged_into: target.getString("merged_into"), merged_from: recs.filter((m) => m.id !== target.id).map((m) => m.id),
      first_seen: target.getString("first_seen"), last_seen: target.getString("last_seen"), archived: gone || target.getBool("archived"),
    };
    for (const f of VALUE_FIELDS) {
      item[f] = f === "remaining_known" ? win.getBool(f) : f === "remaining_pct" || f === "refresh_interval_min" ? win.getFloat(f) : win.getString(f);
    }
    const vu = parseTime(item.value_updated_at, 0);
    item.stale = vu > 0 && now - vu > (item.refresh_interval_min || 60) * 60000;
    item.sessions = [];
    for (const nid of nids) for (const s of sessByNode[nid] || []) item.sessions.push(s);

    if (scope === "account" || kind === "plan" || kind === "credit" || !gKey) { accounts.push(item); continue; }
    if (!groups[gKey]) {
      const uniq = (f) => Array.from(new Set(gNodes.map(f).filter((x) => x))).sort();
      groups[gKey] = {
        installation: gKey.startsWith("node:") ? "" : gKey, label: gLabel,
        workspaces: uniq((n) => wsName[n.getString("workspace")]), harnesses: uniq((n) => n.getString("harness")), items: [],
      };
    }
    groups[gKey].items.push(item);
  }
  const machines = Object.keys(groups).map((k) => groups[k]).sort((a, b) => (a.label + a.installation < b.label + b.installation ? -1 : 1));

  const flat = accounts.concat(...machines.map((m) => m.items));
  const count = (f) => flat.filter(f).length;
  let gpus = 0;
  for (const it of flat) if (it.kind === "hardware" && it.details && Array.isArray(it.details.gpus)) gpus += it.details.gpus.length;
  return {
    accounts, machines,
    summary: {
      machines_reporting: machines.length, gpus,
      local_models: count((i) => i.kind === "local_model"), hosted_models: count((i) => i.kind === "hosted_model"), in_use: count((i) => i.status === "in_use"),
      exhausted: count((i) => i.status === "exhausted"), plans: count((i) => i.kind === "plan"),
    },
  };
}

// Owner edit. Returns {status, body}. Only the listed fields change; every text is secret-checked.
function editResource(app, util, body) {
  const id = String(body.id || "");
  let rec;
  try { rec = app.findRecordById("resources", id); } catch (_) { return { status: 404, body: { error: "not_found" } }; }
  const texts = {};
  for (const f of ["label", "limit_text", "credits", "reset_at"]) {
    if (body[f] === undefined) continue;
    if (typeof body[f] !== "string") return { status: 400, body: { error: "invalid_" + f } };
    if (util.utf8ByteLength(body[f]) > MAX_TEXT) return { status: 400, body: { error: "text_too_long" } };
    texts[f] = body[f].trim();
  }
  if (util.hasSecretPattern(texts)) return { status: 400, body: { error: "secret_rejected" } };
  if (texts.reset_at && isNaN(Date.parse(texts.reset_at))) return { status: 400, body: { error: "invalid_reset_at" } };
  const p = body.remaining_pct;
  if (p !== undefined && p !== null && !(typeof p === "number" && p >= 0 && p <= 100)) return { status: 400, body: { error: "invalid_remaining_pct" } };

  for (const f of Object.keys(texts)) rec.set(f, texts[f]);
  if (p !== undefined) {
    rec.set("remaining_pct", p === null ? 0 : p);
    rec.set("remaining_known", p !== null);
  }
  // Only a value edit claims ownership of the value; a label-only edit leaves the reported value's source and age alone.
  if (["remaining_pct", "limit_text", "credits", "reset_at"].some((f) => body[f] !== undefined)) {
    rec.set("value_source", "owner");
    rec.set("value_updated_by", "owner");
    rec.set("value_updated_at", new Date().toISOString());
  }
  // in_use is only known from the last report: an edit keeps it unless the value now reads exhausted.
  const d = jsonField(rec, "details") || {};
  rec.set("status", computeStatus(rec, { kind: rec.getString("kind"), inUse: rec.getString("status") === "in_use" || Boolean(d.loaded) }));
  app.save(rec);
  return { status: 200, body: { ok: true, id } };
}

// Display-only merge: sets merged_into, never touches resource_access. into="" undoes it.
function mergeResources(app, body) {
  const from = String(body.from || ""), into = String(body.into || "");
  const get = (id) => { try { return app.findRecordById("resources", id); } catch (_) { return null; } };
  const a = get(from);
  if (!a) return { status: 404, body: { error: "not_found" } };
  if (!into) {
    a.set("merged_into", "");
    app.save(a);
    return { status: 200, body: { ok: true } };
  }
  if (from === into) return { status: 400, body: { error: "merge_self" } };
  const b = get(into);
  if (!b) return { status: 404, body: { error: "not_found" } };
  const ok = (r) => r.getString("scope") === "account" || r.getString("scope") === "node";
  if (a.getString("kind") !== b.getString("kind") || !ok(a) || !ok(b)) return { status: 400, body: { error: "merge_kind_mismatch" } };
  for (let cur = b, i = 0; cur && i < 50; i++) {
    if (cur.id === from) return { status: 400, body: { error: "merge_cycle" } };
    cur = cur.getString("merged_into") ? get(cur.getString("merged_into")) : null;
  }
  a.set("merged_into", into);
  app.save(a);
  return { status: 200, body: { ok: true } };
}

// Resources not reported for 30 days are archived (kept, hidden unless gone=1).
function archiveStale(app, nowMs) {
  const cutoff = new DateTime(new Date(nowMs - 30 * 86400000).toISOString()).string();
  let n = 0;
  for (;;) {
    const rows = app.findRecordsByFilter("resources", 'archived = false && last_seen != "" && last_seen < {:c}', "", PAGE, 0, { c: cutoff }) || [];
    for (const r of rows) { r.set("archived", true); app.save(r); n++; }
    if (rows.length < PAGE) return n;
  }
}

// Deletes what deleted nodes left behind: their machines' rows and limits. An account no node uses
// may come back (a machine switching accounts), so it is deleted only once it is archived.
// ponytail: reads whole tables, as the Resources page does; switch to a query if hubs grow to many thousands of rows.
function removeOrphans(app) {
  const nodes = {};
  const insts = {};
  for (const n of findAll(app, "nodes", "id != ''", "id")) {
    nodes[n.id] = n;
    insts[n.getString("installation")] = true;
  }
  const reported = {};
  for (const a of findAll(app, "resource_access", "id != ''", "id")) reported[a.getString("resource")] = true;
  const live = liveTest(nodes, reported);
  const all = findAll(app, "resources", "id != ''", "id");
  const byId = {};
  for (const r of all) byId[r.id] = r;
  // A merged row is shown and edited as its target, so a target stays while any row merged into it is live.
  const keep = {};
  for (const r of all) {
    if (!live(r)) continue;
    for (let cur = r; cur && !keep[cur.id]; cur = byId[cur.getString("merged_into")]) keep[cur.id] = true;
  }
  for (const r of all) {
    if (!keep[r.id] && (r.getString("scope") !== "account" || r.getBool("archived"))) app.delete(r);
  }
  for (const m of findAll(app, "machine_policy", "id != ''", "id")) {
    if (!insts[m.getString("installation")]) app.delete(m);
  }
}

module.exports = { removeOrphans, buildSecurityOverview, upsertFromReport, resourceKey, buildInventory, editResource, mergeResources, archiveStale };
