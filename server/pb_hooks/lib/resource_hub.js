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
function planItems(node, merged, installation) {
  const nodeId = node.id;
  const out = [];
  const add = (kind, ctx, label, details, extra) => {
    const key = resourceKey(kind, Object.assign({ installation, nodeId }, ctx));
    out.push(Object.assign({ key, kind, label: cap(label), name: cap(ctx.name || ctx.provider || ""), details }, extra || {}));
  };
  const machineScope = installation ? "machine" : "node";

  if (merged.hardware && typeof merged.hardware === "object") {
    add("hardware", {}, node.getString("machine") || "hardware", merged.hardware, { scope: machineScope });
  }
  for (const m of merged.local_models || []) {
    if (!m || !m.name) continue;
    const runtime = String(m.runtime || "other");
    add("local_model", { runtime, name: String(m.name) }, String(m.name), m, {
      scope: machineScope, inUse: Boolean(m.loaded),
    });
  }
  for (const c of merged.cloud_tools || []) {
    if (!c || !c.name || !c.available) continue;
    add("cloud_cli", { name: String(c.name) }, String(c.name), c, { scope: machineScope });
  }
  for (const a of merged.api_access || []) {
    if (!a || !a.provider || !a.configured) continue;
    add("api", { provider: String(a.provider) }, String(a.provider), { provider: a.provider, env_var: a.env_var || "" }, { scope: machineScope });
  }
  const scopeOf = (fp) => (FP_RE.test(fp || "") ? "account" : "node");
  for (const q of merged.quotas || []) {
    if (!q || !q.harness) continue;
    const fp = q.account_fingerprint || "";
    add("plan", { name: String(q.harness), fingerprint: fp }, `${q.harness}${q.plan ? " " + q.plan : ""}`,
      { plan: q.plan || "", note: q.note || "", source: q.source || "" },
      { scope: scopeOf(fp), q, limitText: cap(q.plan), credits: cap(q.credits) });
  }
  for (const s of merged.session_items || []) {
    if (!s || !s.name || (s.category !== "credit" && s.category !== "compute")) continue;
    const fp = s.account_fingerprint || "";
    add("credit", { name: String(s.name).toLowerCase(), fingerprint: fp }, String(s.name),
      { category: s.category, note: s.note || "", source: s.source || "", status: s.status || "" },
      { scope: scopeOf(fp), q: s, inUse: Boolean(s.in_use), credits: cap(s.credits) });
  }
  return out;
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
function upsertFromReport(txApp, node, merged, machinePolicy, nowIso) {
  const util = require(`${__hooks}/lib/util.js`);
  const installation = node.getString("installation");
  const nowMs = Date.parse(nowIso);
  const items = planItems(node, merged, installation);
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
      const t = parseTime(q.updated_at, nowMs);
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

  // This node's own evidence only: add/refresh rows for items it reports, drop rows for items it no longer does.
  const have = txApp.findRecordsByFilter("resource_access", "node = {:n}", "", 2000, 0, { n: node.id }) || [];
  const haveByRes = {};
  for (const a of have) haveByRes[a.getString("resource")] = a;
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
    if (!wantedIds[a.getString("resource")]) {
      txApp.delete(a);
      accessRemoved++;
    }
  }

  upsertMachinePolicy(txApp, installation, machinePolicy, nowIso);
  return { upserted, accessKept: Object.keys(wanted).length, accessRemoved };
}

module.exports = { upsertFromReport, resourceKey };
