/// <reference path="../pb_data/types.d.ts" />

// v1.2.0-beta.1 Resource & Quota Hub routes.
// Non-destructively merges probed local resources (source: "probe") with
// session-memory items and harness subscription quotas (source: "session" | "manual").
// Strictly rejects any payload containing secret-like tokens or keys.

routerAdd("POST", "/api/cote/resources/report", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  const node = util.nodeOrDeny(e);

  const body = e.requestInfo().body || {};
  const encoded = JSON.stringify(body);
  if (util.utf8ByteLength(encoded) > 8192) {
    return e.json(400, { error: "payload_too_large" });
  }

  if (util.hasSecretPattern(body)) {
    return e.json(400, { error: "secret_rejected" });
  }

  const parseJsonField = (rec, name, fallback) => {
    if (!rec) return fallback;
    try {
      const raw = rec.getString(name);
      if (!raw) return fallback;
      const parsed = JSON.parse(raw);
      return parsed !== null && parsed !== undefined ? parsed : fallback;
    } catch (_) {
      return fallback;
    }
  };

  let resp = {};
  const telemetry = util.extractNodeTelemetry(e, null);
  const nowIso = new Date().toISOString();

  try {
  $app.runInTransaction((txApp) => {
    // The installation id must be on the node record before keys are derived from it.
    const freshNode = txApp.findRecordById("nodes", node.id);
    const pinned = freshNode.getString("installation");
    // A node is pinned to its first installation id; a report under another id must not write that machine's rows.
    if (telemetry.installation && pinned && pinned !== telemetry.installation) throw new Error("installation_mismatch");
    if (util.applyNodeTelemetry(freshNode, telemetry)) txApp.save(freshNode);
    const existing = txApp.findRecordsByFilter(
      "node_resources",
      "node = {:node}",
      "",
      1,
      0,
      { node: node.id }
    );
    let rec;
    if (existing && existing.length > 0) {
      rec = existing[0];
    } else {
      const col = txApp.findCollectionByNameOrId("node_resources");
      rec = new Record(col);
      rec.set("node", node.id);
      rec.set("workspace", node.getString("workspace"));
      rec.set("share_with_peers", false);
    }

    if (body.share_with_peers !== undefined) {
      rec.set("share_with_peers", Boolean(body.share_with_peers));
    }
    if (body.hardware !== undefined && typeof body.hardware === "object") {
      rec.set("hardware", body.hardware);
    }
    if (body.local_models !== undefined && Array.isArray(body.local_models)) {
      rec.set("local_models", body.local_models.slice(0, 100));
    }
    if (body.cloud_tools !== undefined && Array.isArray(body.cloud_tools)) {
      rec.set("cloud_tools", body.cloud_tools.slice(0, 60));
    }
    if (body.api_access !== undefined && Array.isArray(body.api_access)) {
      rec.set("api_access", body.api_access.slice(0, 60));
    }

    // Non-destructive merge for session_items keyed on (category, name)
    if (Array.isArray(body.session_items) || body.remove_session_item) {
      const curItems = parseJsonField(rec, "session_items", []);
      const byKey = {};
      if (Array.isArray(curItems)) {
        for (let i = 0; i < curItems.length; i++) {
          const it = curItems[i];
          if (it && it.name) {
            const k = `${String(it.category || "other").toLowerCase()}\0${String(it.name).toLowerCase()}`;
            byKey[k] = it;
          }
        }
      }
      if (body.remove_session_item && typeof body.remove_session_item === "object") {
        const rk = `${String(body.remove_session_item.category || "other").toLowerCase()}\0${String(body.remove_session_item.name || "").toLowerCase()}`;
        delete byKey[rk];
      }
      if (Array.isArray(body.session_items)) {
        for (let i = 0; i < body.session_items.length; i++) {
          const it = body.session_items[i];
          if (!it || !String(it.name || "").trim()) continue;
          const cat = String(it.category || "other").trim().toLowerCase();
          const name = util.sliceUTF8(String(it.name).trim(), 80);
          const k = `${cat}\0${name.toLowerCase()}`;
          let refMin = parseInt(String(it.refresh_interval_min || "60"), 10);
          if (isNaN(refMin) || refMin < 5) refMin = 60;
          if (refMin > 1440) refMin = 1440;
          const stStr = util.sliceUTF8(String(it.status || (it.in_use ? "in_use" : "available")).trim(), 60);
          byKey[k] = {
            category: cat,
            name: name,
            status: stStr,
            in_use: Boolean(it.in_use) || stStr === "in_use",
            credits: util.sliceUTF8(String(it.credits || "").trim(), 80),
            note: util.sliceUTF8(String(it.note || "").trim(), 240),
            refresh_interval_min: refMin,
            source: ["probe", "session", "manual"].includes(String(it.source || "")) ? String(it.source) : "session",
            updated_at: it.updated_at || nowIso,
          };
          if (/^[0-9a-f]{16}$/.test(String(it.account_fingerprint || ""))) byKey[k].account_fingerprint = it.account_fingerprint;
        }
      }
      const mergedItems = Object.keys(byKey).sort().map((k) => byKey[k]).slice(0, 60);
      rec.set("session_items", mergedItems);
    }

    // Non-destructive merge for quotas keyed on harness/provider
    if (Array.isArray(body.quotas)) {
      const curQuotas = parseJsonField(rec, "quotas", []);
      const qByKey = {};
      if (Array.isArray(curQuotas)) {
        for (let i = 0; i < curQuotas.length; i++) {
          const q = curQuotas[i];
          if (q && q.harness) {
            qByKey[String(q.harness).toLowerCase()] = q;
          }
        }
      }
      for (let i = 0; i < body.quotas.length; i++) {
        const q = body.quotas[i];
        if (!q || !String(q.harness || "").trim()) continue;
        const hName = util.sliceUTF8(String(q.harness).trim(), 60);
        let qRefMin = parseInt(String(q.refresh_interval_min || "60"), 10);
        if (isNaN(qRefMin) || qRefMin < 5) qRefMin = 60;
        if (qRefMin > 1440) qRefMin = 1440;
        const entry = {
          harness: hName,
          plan: util.sliceUTF8(String(q.plan || "").trim(), 60),
          credits: util.sliceUTF8(String(q.credits || "").trim(), 80),
          note: util.sliceUTF8(String(q.note || "").trim(), 240),
          reset_at: String(q.reset_at || "").trim(),
          refresh_interval_min: qRefMin,
          source: ["probe", "session", "manual"].includes(String(q.source || "")) ? String(q.source) : "session",
          updated_at: q.updated_at || nowIso,
        };
        if (/^[0-9a-f]{16}$/.test(String(q.account_fingerprint || ""))) entry.account_fingerprint = q.account_fingerprint;
        if (q.remaining_pct !== undefined && q.remaining_pct !== null && !isNaN(Number(q.remaining_pct))) {
          entry.remaining_pct = Math.max(0, Math.min(100, Math.round(Number(q.remaining_pct))));
          entry.used_pct = 100 - entry.remaining_pct;
        } else if (q.used_pct !== undefined && q.used_pct !== null && !isNaN(Number(q.used_pct))) {
          entry.used_pct = Math.max(0, Math.min(100, Math.round(Number(q.used_pct))));
          entry.remaining_pct = 100 - entry.used_pct;
        }
        qByKey[hName.toLowerCase()] = entry;
      }
      const mergedQuotas = Object.keys(qByKey).sort().map((k) => qByKey[k]).slice(0, 30);
      rec.set("quotas", mergedQuotas);
    }

    // A policy-only report (sent after `cote collab/mode/trust`) must not make old inventory look fresh.
    const inventory = ["hardware", "local_models", "cloud_tools", "api_access", "session_items", "quotas", "remove_session_item"]
      .some((k) => body[k] !== undefined && body[k] !== null);
    if (inventory || rec.isNew()) rec.set("reported_at", new DateTime());
    txApp.save(rec);

    const hub = require(`${__hooks}/lib/resource_hub.js`);
    hub.upsertFromReport(
      txApp,
      freshNode,
      {
        hardware: parseJsonField(rec, "hardware", null),
        local_models: parseJsonField(rec, "local_models", []),
        cloud_tools: parseJsonField(rec, "cloud_tools", []),
        api_access: parseJsonField(rec, "api_access", []),
        session_items: parseJsonField(rec, "session_items", []),
        quotas: parseJsonField(rec, "quotas", []),
      },
      body,
      body.machine_policy,
      nowIso
    );

    resp = {
      ok: true,
      node_id: node.id,
      share_with_peers: rec.getBool("share_with_peers"),
      reported_at: rec.getString("reported_at"),
    };
  });
  } catch (err) {
    if (String(err).indexOf("secret_rejected") >= 0) return e.json(400, { error: "secret_rejected" });
    if (String(err).indexOf("installation_mismatch") >= 0) {
      return e.json(409, {
        error: "installation_mismatch",
        message: "This node belongs to another installation. Re-enroll it on this machine (cote enroll), or ask the owner to clear the node's installation.",
      });
    }
    throw err;
  }

  util.writeAudit($app, "resources.report", util.actorLabel(e), node.id, `share=${resp.share_with_peers}`);
  return e.json(200, resp);
});

routerAdd("GET", "/api/cote/security/overview", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);
  return e.json(200, require(`${__hooks}/lib/resource_hub.js`).buildSecurityOverview($app, e.auth.id));
});

routerAdd("GET", "/api/cote/resources", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);
  const qs = e.request.url.query();
  const q = {};
  for (const k of ["workspace", "harness", "machine", "kind", "status", "q"]) q[k] = String(qs.get(k) || "").trim();
  q.gone = qs.get("gone") === "1";
  return e.json(200, require(`${__hooks}/lib/resource_hub.js`).buildInventory($app, q));
});

routerAdd("POST", "/api/cote/resources/edit", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);
  const body = e.requestInfo().body || {};
  const r = require(`${__hooks}/lib/resource_hub.js`).editResource($app, util, body);
  if (r.status === 200) util.writeAudit($app, "resources.edit", util.actorLabel(e), String(body.id), "owner value");
  return e.json(r.status, r.body);
});

routerAdd("POST", "/api/cote/resources/merge", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);
  const body = e.requestInfo().body || {};
  const r = require(`${__hooks}/lib/resource_hub.js`).mergeResources($app, body);
  if (r.status === 200) util.writeAudit($app, "resources.merge", util.actorLabel(e), String(body.from), `into=${String(body.into || "")}`);
  return e.json(r.status, r.body);
});

routerAdd("POST", "/api/cote/resources/quota", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);

  const body = e.requestInfo().body || {};
  const nodeID = String(body.node_id || "").trim();
  const harness = util.sliceUTF8(String(body.harness || "").trim(), 60);
  if (!nodeID || !harness) {
    return e.json(400, { error: "node_id_and_harness_required" });
  }

  let status = 200;
  let resp = {};

  $app.runInTransaction((txApp) => {
    let nodeRec;
    try {
      nodeRec = txApp.findRecordById("nodes", nodeID);
    } catch (_) {
      status = 404;
      resp = { error: "node_not_found" };
      return;
    }

    const existing = txApp.findRecordsByFilter("node_resources", "node = {:n}", "", 1, 0, { n: nodeID });
    let rec;
    if (existing && existing.length > 0) {
      rec = existing[0];
    } else {
      const col = txApp.findCollectionByNameOrId("node_resources");
      rec = new Record(col);
      rec.set("node", nodeID);
      rec.set("workspace", nodeRec.getString("workspace"));
      rec.set("share_with_peers", false);
    }

    let curQuotas = [];
    try {
      const raw = rec.getString("quotas");
      if (raw) {
        const parsed = JSON.parse(raw);
        if (Array.isArray(parsed)) curQuotas = parsed;
      }
    } catch (_) {
      curQuotas = [];
    }

    const qByKey = {};
    for (let i = 0; i < curQuotas.length; i++) {
      if (curQuotas[i] && curQuotas[i].harness) {
        qByKey[String(curQuotas[i].harness).toLowerCase()] = curQuotas[i];
      }
    }

    let qRefMin = parseInt(String(body.refresh_interval_min || "60"), 10);
    if (isNaN(qRefMin) || qRefMin < 5) qRefMin = 60;
    if (qRefMin > 1440) qRefMin = 1440;
    const entry = {
      harness: harness,
      plan: util.sliceUTF8(String(body.plan || "").trim(), 60),
      credits: util.sliceUTF8(String(body.credits || "").trim(), 80),
      note: util.sliceUTF8(String(body.note || "").trim(), 240),
      reset_at: String(body.reset_at || "").trim(),
      refresh_interval_min: qRefMin,
      source: "manual",
      updated_at: new Date().toISOString(),
    };
    if (body.remaining_pct !== undefined && body.remaining_pct !== null && String(body.remaining_pct) !== "") {
      entry.remaining_pct = Math.max(0, Math.min(100, Math.round(Number(body.remaining_pct))));
      entry.used_pct = 100 - entry.remaining_pct;
    } else if (body.used_pct !== undefined && body.used_pct !== null && String(body.used_pct) !== "") {
      entry.used_pct = Math.max(0, Math.min(100, Math.round(Number(body.used_pct))));
      entry.remaining_pct = 100 - entry.used_pct;
    }
    qByKey[harness.toLowerCase()] = entry;

    rec.set("quotas", Object.keys(qByKey).sort().map((k) => qByKey[k]));
    rec.set("reported_at", new DateTime());
    txApp.save(rec);
    resp = { ok: true, quota: entry };
  });

  if (status === 200) {
    util.writeAudit($app, "resources.quota", util.actorLabel(e), nodeID, `harness=${harness}`);
  }
  return e.json(status, resp);
});
