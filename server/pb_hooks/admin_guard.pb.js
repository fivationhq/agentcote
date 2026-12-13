/// <reference path="../pb_data/types.d.ts" />

routerUse((e) => {
  const flyPort = e.request.header.get("Fly-Forwarded-Port");
  if (flyPort && String(flyPort).trim() !== "") {
    const rawPath = (e.request && e.request.url && e.request.url.path)
      ? String(e.request.url.path)
      : "";
    const path = rawPath.replace(/\/+/g, "/");
    const lower = path.toLowerCase();

    if (
      lower === "/_" ||
      lower.startsWith("/_/") ||
      lower === "/api/settings" ||
      lower.startsWith("/api/settings/") ||
      lower === "/api/backups" ||
      lower.startsWith("/api/backups/") ||
      lower === "/api/logs" ||
      lower.startsWith("/api/logs/") ||
      lower === "/api/crons" ||
      lower.startsWith("/api/crons/")
    ) {
      return e.json(403, { error: "admin_blocked_from_edge" });
    }

    if (lower.startsWith("/api/collections/")) {
      const seg = path.split("/")[3] || "";
      const segLower = seg.toLowerCase();
      let superusersID = "pbc_3142635823";
      try {
        const col = $app.findCollectionByNameOrId("_superusers");
        if (col && col.id) {
          superusersID = String(col.id);
        }
      } catch (_) {
        // fall back to deterministic _superusers collection ID
      }
      if (segLower === "_superusers" || seg === superusersID || segLower === superusersID.toLowerCase()) {
        return e.json(403, { error: "admin_blocked_from_edge" });
      }
    }
  }
  return e.next();
});
