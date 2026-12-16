import { describe, expect, it } from "vitest";
import { NAV_ITEMS, NAV_SECTIONS, NAV_BY_HREF, NAV_SEGMENT_LABELS, sidebarNavSections } from "@/lib/navigation";

describe("navigation single source", () => {
  it("nav items have unique hrefs and label keys", () => {
    const hrefs = NAV_ITEMS.map((i) => i.href);
    expect(new Set(hrefs).size).toBe(hrefs.length);
    const labels = NAV_ITEMS.map((i) => i.labelKey);
    expect(new Set(labels).size).toBe(labels.length);
    expect(NAV_ITEMS.length).toBeGreaterThanOrEqual(4);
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
    // One section means the sidebar blocked
    expect(NAV_SECTIONS.map((s) => s.titleKey)).toEqual(["operations"]);
    for (const section of NAV_SECTIONS) {
      expect(section.items.length).toBeGreaterThan(0);
    }
  });

  it("surfaces every routed page in the sidebar or the palette", () => {
    const sidebarHrefs = sidebarNavSections().flatMap((s) => s.items.map((i) => i.href));
    for (const href of ["/beacons", "/payload-generator", "/listeners"]) {
      expect(sidebarHrefs).toContain(href);
    }
    expect(sidebarHrefs).not.toContain("/settings");
    expect(NAV_BY_HREF["/settings"]).toBe("nav.settings");
  });

  it("keeps every page discoverable in the command palette", () => {
    const paletteItems = NAV_ITEMS.filter((item) => item.discoverable !== false).map((item) => item.href);
    expect(paletteItems).toEqual(NAV_ITEMS.map((item) => item.href));
  });

  it("does not advertise removed pages as destinations", () => {
    const hrefs = NAV_ITEMS.map((i) => i.href);
    for (const dead of [
      "/dashboard",
      "/audit",
      "/events",
      "/loot",
      "/credentials",
      "/ai",
      "/bof",
      "/opsec",
      "/pivoting",
      "/infrastructure",
      "/post-exploitation",
      "/topology",
      "/dns",
      "/profiles",
      "/tokens",
    ]) {
      expect(hrefs).not.toContain(dead);
    }
  });

  it("pins the daily operator destinations in order", () => {
    const rail = sidebarNavSections()[0];
    expect(rail.items.map((i) => i.href)).toEqual([
      "/beacons",
      "/payload-generator",
      "/listeners",
    ]);
  });
});
