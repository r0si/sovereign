// Single source of truth for app navigation. The sidebar renders sections
// from here, and the breadcrumb derives segment labels from the same hrefs,
// so a page added here is automatically labelled everywhere.
import type { LucideIcon } from "lucide-react";
import type { PermissionKey } from "./permission-keys";
import {
  Activity, Bot, Shield, Bug, Clock, Crosshair,
  Boxes,
  Radio, Server, Key, Archive,
  Route,
  FileCode,
  Users, Settings,
} from "lucide-react";

interface NavItemDef {
  href: string;
  labelKey: string;
  icon: LucideIcon;
  badge?: "agents" | "listeners" | "notifications";
  /** When false, omitted from the sidebar (still in Ctrl+K). */
  sidebar?: boolean;
  /** When false, kept addressable for compatibility but omitted from the
   * command palette and default discovery surfaces. */
  discoverable?: boolean;
  /**
   * Any-of permission requirement, mirroring per-route enforcement in
   * internal/server/routes.go. Items without perms are visible to every
   * authenticated operator. UI-only: backend stays authoritative.
   */
  perms?: PermissionKey[];
  /** Page shell contract used by AppLayout and page-level containers. */
  layout?: "standard" | "wide" | "workspace";
}

interface NavSectionDef {
  titleKey: string;
  /** Always visible in the sidebar; cannot be collapsed. */
  pinned?: boolean;
  /** When false, omitted from the sidebar (still in Ctrl+K and breadcrumbs). */
  sidebar?: boolean;
  items: NavItemDef[];
}

/** Ink-wash console navigation: one flat rail, no collapsible sections.
 *
 *  `sidebar: false` items stay routed, searchable in Ctrl+K and labelled in
 *  breadcrumbs, but the rail only carries the operator's daily destinations. */
export const NAV_ITEMS: NavItemDef[] = [
  { href: "/dashboard", labelKey: "nav.dashboard", icon: Activity, perms: ["agents.read"] },
  { href: "/beacons", labelKey: "nav.beacons", icon: Bug, badge: "agents", perms: ["agents.read"] },
  { href: "/post-exploitation", labelKey: "nav.post_exploitation", icon: Crosshair, perms: ["agents.read"] },
  { href: "/listeners", labelKey: "nav.listeners", icon: Radio, badge: "listeners", perms: ["listeners.read"] },
  { href: "/events", labelKey: "nav.events", icon: Clock, badge: "notifications", perms: ["agents.read"] },
  { href: "/loot", labelKey: "nav.loot", icon: Archive, perms: ["agents.read"] },
  { href: "/credentials", labelKey: "nav.credentials", icon: Key, perms: ["credentials.read"] },
  { href: "/ai", labelKey: "nav.ai", icon: Bot, layout: "workspace", perms: ["ai.use"] },
  { href: "/audit", labelKey: "nav.audit", icon: Shield, perms: ["audit.read"] },
  // Palette-only pages: reachable from Ctrl+K and direct links.
  { href: "/payload-generator", labelKey: "nav.generate", icon: Boxes, perms: ["agents.read"], sidebar: false },
  { href: "/infrastructure", labelKey: "nav.infrastructure", icon: Server, sidebar: false },
  { href: "/bof", labelKey: "nav.bof", icon: FileCode, perms: ["agents.read"], sidebar: false },
  { href: "/opsec", labelKey: "nav.opsec", icon: Shield, perms: ["opsec.read"], sidebar: false },
  { href: "/pivoting", labelKey: "nav.pivoting", icon: Route, perms: ["agents.read"], sidebar: false },
  { href: "/settings", labelKey: "nav.settings", icon: Settings, perms: ["settings.read"], sidebar: false },
  { href: "/users", labelKey: "nav.users", icon: Users, perms: ["users.read"], sidebar: false },
];

/** One section: the rail renders its items in order, without a heading. */
export const NAV_SECTIONS: NavSectionDef[] = [
  { titleKey: "operations", items: NAV_ITEMS },
];

/** Items the sidebar renders (everything not marked palette-only). */
export function sidebarNavSections(sections: NavSectionDef[] = NAV_SECTIONS): NavSectionDef[] {
  return sections
    .filter((s) => s.sidebar !== false)
    .map((s) => ({ ...s, items: s.items.filter((i) => i.sidebar !== false) }))
    .filter((s) => s.items.length > 0);
}

/**
 * Items the current operator may open: no perms requirement, or any-of the
 * held permissions. Unknown permission state (still loading) shows everything
 * — backend enforcement is authoritative.
 */
export function filterNavByPermissions(
  items: NavItemDef[],
  permissions: readonly PermissionKey[] | null | undefined,
): NavItemDef[] {
  if (!permissions) return items;
  return items.filter((i) => !i.perms || i.perms.some((p) => permissions.includes(p)));
}

/** Dynamic child routes whose permissions intentionally differ from their
 *  parent navigation item. Longest-prefix nav matching cannot express :id. */
export const ROUTE_PERMISSION_OVERRIDES: ReadonlyArray<{
  pattern: RegExp;
  perms: readonly PermissionKey[];
  mode?: "any" | "all";
}> = [
  { pattern: /^\/beacons\/[^/]+\/files(?:\/|$)/, perms: ["files.read"] },
  { pattern: /^\/beacons\/[^/]+\/shell(?:\/|$)/, perms: ["agents.read", "agents.write", "tasks.read"], mode: "all" },
  { pattern: /^\/beacons\/[^/]+\/screen(?:\/|$)/, perms: ["agents.read", "agents.write"], mode: "all" },
  { pattern: /^\/beacons\/[^/]+\/remote-desktop(?:\/|$)/, perms: ["agents.read", "agents.write"], mode: "all" },
];

/** href -> labelKey for every top-level page. */
export const NAV_BY_HREF: Record<string, string> = Object.fromEntries(
  NAV_ITEMS.map((i) => [i.href, i.labelKey]),
);

/** href -> icon component for automatic PageHeader icon resolution. */
export const NAV_ICON_BY_HREF: Record<string, LucideIcon> = Object.fromEntries(
  NAV_ITEMS.map((i) => [i.href, i.icon]),
);

export const NAV_LAYOUT_BY_HREF: Record<string, "standard" | "wide" | "workspace"> = Object.fromEntries(
  NAV_ITEMS.map((i) => [i.href, i.layout ?? "wide"]),
);

/** breadcrumb segment (dashes normalized to underscores) -> labelKey. */
export const NAV_SEGMENT_LABELS: Record<string, string> = Object.fromEntries(
  NAV_ITEMS.map((i) => [i.href.replace(/^\//, "").replace(/-/g, "_"), i.labelKey]),
);

/** Sub-route segment -> labelKey for per-page document.title. */
const SUB_ROUTE_TITLE_KEYS: Record<string, string> = {
  config: "nav.beacon_config",
  shell: "nav.beacon_shell",
  files: "nav.files",
  screen: "nav.beacon_screen",
  "remote-desktop": "nav.beacon_rdp",
  token: "nav.beacon_token",
  traffic: "nav.traffic",
  persistence: "nav.beacon_persistence",
};

/** Resolve the i18n label key for a pathname (deepest named segment first).
 *  UUID/numeric segments are skipped so agent detail pages fall back to the
 *  parent section label. Returns null when no segment has a label. */
export function getPageTitleKey(pathname: string): string | null {
  const segments = pathname.split("/").filter(Boolean);
  for (let i = segments.length - 1; i >= 0; i--) {
    const seg = segments[i];
    if (seg.match(/^[0-9a-f]{8}-[0-9a-f]{4}-/i) || seg.match(/^\d+$/)) continue;
    const subKey = SUB_ROUTE_TITLE_KEYS[seg];
    if (subKey) return subKey;
    const navKey = NAV_SEGMENT_LABELS[seg] || NAV_SEGMENT_LABELS[seg.replace(/-/g, "_")];
    if (navKey) return navKey;
  }
  return null;
}
