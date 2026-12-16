/**
 * Route id -> lazy page import, shared by the router table (src/router.tsx)
 * and nav prefetching (src/lib/route-prefetch.ts).
 */
export const ROUTE_PAGE_IMPORTS: Record<string, () => Promise<{ default: unknown }>> = {
  beacons: () => import("@/pages/beacons/BeaconsPageContent"),
  listeners: () => import("@/pages/listeners/ListenersPageContent"),
  "payload-generator": () => import("@/pages/payload-generator/PayloadGeneratorPage"),
  settings: () => import("@/pages/settings/SettingsPage"),
};
