/// <reference path="../pb_data/types.d.ts" />

routerUse((e) => {
  const flyPort = e.request.header.get("Fly-Forwarded-Port");
  if (flyPort && String(flyPort).trim() !== "") {
    const rawPath = (e.request && e.request.url && e.request.url.path)
      ? String(e.request.url.path)
      : "";
    const path = rawPath.replace(/\/+/g, "/");
    if (
      path === "/_" ||
      path.startsWith("/_/") ||
      path === "/api/collections/_superusers" ||
      path.startsWith("/api/collections/_superusers/")
    ) {
      return e.json(403, { error: "admin_blocked_from_edge" });
    }
  }
  return e.next();
});
