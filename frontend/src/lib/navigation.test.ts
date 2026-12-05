import { describe, expect, it } from "vitest";
import { NAV_ITEMS, NAV_SECTIONS, NAV_BY_HREF, NAV_SEGMENT_LABELS, sidebarNavSections } from "@/lib/navigation";

describe("navigation single source", () => {
  it("nav items have unique hrefs and label keys", () => {
    const hrefs = NAV_ITEMS.map((i) => i.href);
    expect(new Set(hrefs).size).toBe(hrefs.length);
    const labels = NAV_ITEMS.map((i) => i.labelKey);
    expect(new Set(labels).size).toBe(labels.length);
    expect(NAV_ITEMS.length).toBeGreaterThanOrEqual(15);
  });

  it("every item label key uses the nav.* namespace", () => {
    for (const item of NAV_ITEMS) {
      expect(item.labelKey).toMatch(/^nav\./);
    }
  });

  it("NAV_BY_HREF maps every top-level page", () => {
    for (const item of NAV_ITEMS) {
      expect(NAV_BY_HREF[item.href]).toBe(item.labelKey);
    }
  });

  it("NAV_SEGMENT_LABELS covers every href normalized for breadcrumbs", () => {
    for (const item of NAV_ITEMS) {
      const seg = item.href.replace(/^\//, "").replace(/-/g, "_");
      expect(NAV_SEGMENT_LABELS[seg]).toBe(item.labelKey);
    }
  });

  it("keeps a single flat rail section and no group headings", () => {
    // One section means the sidebar renders no heading buttons at all; the
    // items are the only thing in the rail.
    expect(NAV_SECTIONS.map((s) => s.titleKey)).toEqual(["operations"]);
    for (const section of NAV_SECTIONS) {
      expect(section.items.length).toBeGreaterThan(0);
    }
  });

  it("surfaces every routed page in the sidebar or the palette", () => {
    const sidebarHrefs = sidebarNavSections().flatMap((s) => s.items.map((i) => i.href));
    for (const href of ["/dashboard", "/beacons", "/post-exploitation", "/listeners", "/events", "/loot", "/credentials", "/ai", "/audit"]) {
      expect(sidebarHrefs).toContain(href);
    }
    // Palette-only pages stay addressable and labelled.
    for (const href of ["/payload-generator", "/infrastructure", "/bof", "/opsec", "/pivoting", "/settings", "/users"]) {
      expect(sidebarHrefs).not.toContain(href);
      expect(NAV_BY_HREF[href]).toBeTruthy();
    }
  });

  it("keeps every page discoverable in the command palette", () => {
    const paletteItems = NAV_ITEMS.filter((item) => item.discoverable !== false).map((item) => item.href);
    expect(paletteItems).toEqual(NAV_ITEMS.map((item) => item.href));
  });

  it("does not advertise merged routes as sidebar destinations", () => {
      const hrefs = NAV_ITEMS.map((i) => i.href);
      // All of these are tabs (of /generate, /events or /beacons/:id) rather
      // than destinations. /notifications joined them when the alerts tab
      // absorbed the standalone page; its unread badge rides on /timeline.
      for (const dead of [
        "/builds",
        "/profiles",
        "/packer",
        "/stager",
        "/tasks",
        "/files",
        "/notifications",
        "/groups",
        "/tags",
        "/autotag",
        "/circuit-breaker",
        "/proxy-chains",
        "/dns",
        "/domain-fronting",
        "/transport-matrix",
        "/attack",
        "/roles",
        "/integrations",
        "/tokens",
        "/topology",
        "/phishing",
        "/cloud",
        "/ntlm",
        "/traffic",
        "/bloodhound",
        "/macros",
        "/campaign",
        "/scanner",
        "/lateral",
        "/privilege-escalation",
        "/toolkit",
        "/chat",
      ]) {
        expect(hrefs).not.toContain(dead);
      }
    });

  it("pins the daily operator destinations in order", () => {
    const rail = sidebarNavSections()[0];
    expect(rail.items.map((i) => i.href)).toEqual([
      "/dashboard",
      "/beacons",
      "/post-exploitation",
      "/listeners",
      "/events",
      "/loot",
      "/credentials",
      "/ai",
      "/audit",
    ]);
    // The notification count stays visible on the unified events entry.
    expect(rail.items.some((i) => i.badge === "notifications")).toBe(true);
  });

  it("keeps palette-only destinations out of the rail but labelled", () => {
    const paletteOnly = NAV_ITEMS.filter((i) => i.sidebar === false).map((i) => i.href);
    expect(paletteOnly).toEqual(
      expect.arrayContaining(["/payload-generator", "/infrastructure", "/bof", "/opsec", "/pivoting", "/settings", "/users"]),
    );
    expect(paletteOnly).not.toContain("/audit");
    expect(NAV_BY_HREF["/settings"]).toBe("nav.settings");
  });
});
