import { describe, it, expect } from "vitest";
import { router, requiredPerms } from "./router";

// The route table is the single source of truth for paths: a duplicated path
// would silently shadow one page behind another, so fail loudly instead.
function collectPaths(routes: { path?: string; children?: unknown[] }[], out: string[]): string[] {
  for (const r of routes) {
    if (r.path) out.push(r.path);
    const kids = (r as { children?: { path?: string; children?: unknown[] }[] }).children;
    if (kids) collectPaths(kids, out);
  }
  return out;
}

describe("router table", () => {

  it("requires files.read for the beacon files child route", () => {
    expect(requiredPerms("/beacons/agent-1/files")).toEqual(["files.read"]);
    expect(requiredPerms("/beacons/agent-1")).toEqual(["agents.read"]);
    expect(requiredPerms("/beacons")).toEqual(["agents.read"]);
  });
  it("has no duplicate paths", () => {
    const paths = collectPaths(router.routes as never, []);
    const dupes = paths.filter((p, i) => paths.indexOf(p) !== i);
    expect(dupes).toEqual([]);
  });

  it("registers every top-level section exactly once", () => {
    const paths = collectPaths(router.routes as never, []);
    // "tasks" is a tab of /events now, not a top-level route.
    for (const section of ["beacons", "events", "loot", "settings", "payload-generator"]) {
      expect(paths.filter((p) => p === `/${section}`)).toHaveLength(1);
    }
  });

  it("registers the standalone engagement chat workspace", () => {
    const paths = collectPaths(router.routes as never, []);
    expect(paths.filter((p) => p === "/chat")).toHaveLength(1);
  });

  // The former top-level stubs rendered nothing and bounced the operator to a
  // tab elsewhere, so they were removed rather than kept as redirect routes.
  // This locks that in: reintroducing one would silently re-add a dead URL.
  it("does not register the removed redirect-stub sections", () => {
    const paths = collectPaths(router.routes as never, []);
    for (const gone of [
      "/builds",
      "/packer",
      "/profiles",
      "/stager",
      "/tasks",
      "/files",
      "/notifications",
      "/agents",
      "/timeline",
      "/generate",
      "/privesc",
      "/chain",
      "/asset-organization",
    ]) {
      expect(paths).not.toContain(gone);
    }
    // ...and the content they pointed at is still served.
    for (const host of ["/payload-generator", "/events"]) {
      expect(paths).toContain(host);
    }
  });
});
