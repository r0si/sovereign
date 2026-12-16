// Central registry of UI polling cadences (ms). Named by concern so call sites
// read intent instead of magic numbers; tuned together as one table.
//
// Desktop console: the WebSocket carries live state, so pollers are slow
// drift-correction safety nets. Cadences were raised to keep idle CPU,
// network traffic and re-render pressure low on a single-operator desktop.
export const POLL = {
  /** Global dashboard stats (sidebar badges, dashboards). */
  stats: 60_000,
  /** Agents/beacons list auto-refresh. */
  agents: 60_000,
  /** Task center grid poll. */
  tasks: 60_000,
  /** Agent-detail task drift correction between WS merges. */
  taskCorrection: 60_000,
  /** Topology graph refresh. */
  topology: 30_000,
  /** Privesc / misc listings. */
  listing: 20_000,
  /** Active-scan fast poll while a scan is running. */
  scanActive: 5_000,
  /** Fallback task poll while the WebSocket is down. */
  wsDownPoll: 15_000,
  /** Slow drift correction for surfaces already live-updated over the
   * WebSocket: a long-interval safety net when the WS is connected, replaced
   * by the tighter cadence below while the WS is down. */
  wsDrift: 600_000,
  /** Shell page agent status (online/offline overlay). */
  shellStatus: 15_000,
  /** Relative-time "now" ticker. */
  clockTick: 30_000,
  /** Circuit-breaker breaker state page. */
  circuitBreaker: 30_000,

  /** DNS record/listener status page (nearly static; refresh on toggle). */
  dns: 60_000,
  /** Password-spray agents listing. */
  spray: 60_000,
  /** Dashboard ops aggregate fetch (outside the WS stats stream). */
  opsHome: 30_000,
  /** Listener list page. */
  listeners: 30_000,
  /** Report run data page. */
  report: 60_000,
  /** Pivoting relay/forward status page (nearly static; refresh on action). */
  pivoting: 60_000,
  /** Traffic page auto-refresh. No WS stream carries traffic entries, so this
   * poll *is* the page's live update (on by default). */
  traffic: 30_000,
  /** Dashboard active-missions board. */
  missions: 60_000,
  /** Timeline events stream while the WS is connected. */
  events: 60_000,
  /** Timeline events stream fallback while the WS is down. */
  eventsFallback: 20_000,
  /** Error-toast throttle window for polling fetchers (default cadence). */
  toastThrottle: 10_000,
  /** Error-toast throttle for slow-polling (30s) surfaces. */
  toastThrottleLong: 30_000,
  /** Error-toast throttle for fast-polling (5s) surfaces. */
  toastThrottleShort: 5_000,
  /** Error-toast throttle for alert/notification surfaces. */
  toastThrottleAlerts: 15_000,
  /** Cloud credential-steal progress poll while an operation is in flight. */
  stealPoll: 5_000,
  /** AI-page cadence: active run statuses and the pending-intent/approval
   * queue (server-side `status=active` keeps responses small). */
  aiRuns: 10_000,
} as const;
