import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";

/**
 * One row from GET /api/timeline/data.
 *
 * The server sends `action` / `details` / `user` / `ip` / `agent_name` /
 * `success`; this shape previously declared only `title`/`description`, which
 * the endpoint never emits - so every timeline row rendered as a bare "audit"
 * with an empty payload and the operator could not see who did what.
 */
export interface TimelineEvent {
  id?: string | number;
  timestamp?: string;
  type?: string;
  /** What happened, e.g. "[OK] shell whoami" or "login". */
  action?: string;
  /** Free-form body: task output, audit details. */
  details?: string;
  /** Operator or account that performed the action. */
  user?: string;
  /** Source address of the request. */
  ip?: string;
  agent_id?: string;
  agent_name?: string;
  success?: boolean;
  /** Legacy/alternate field names kept for backwards compatibility. */
  title?: string;
  description?: string;
  username?: string;
  url?: string;
}

export type EventsTab = "stream" | "tasks" | "alerts" | "traffic";
export const EVENTS_TABS: readonly EventsTab[] = ["stream", "tasks", "alerts", "traffic"];

export type UnifiedSource = "timeline" | "task" | "alert";

export type EventTimeWindow = "all" | "15m" | "1h" | "24h";
export const EVENT_TIME_WINDOWS: readonly EventTimeWindow[] = ["all", "15m", "1h", "24h"];

export interface UnifiedEvent {
  id: string;
  at: string;
  source: UnifiedSource;
  kind: string;
  title: string;
  detail: string;
  agentId?: string;
  /** Hostname resolved by the server; falls back to the id in the UI. */
  agentName?: string;
  href?: string;
  status?: string;
  /** Operator/account that caused the event. */
  user?: string;
  /** Client address the server recorded. */
  ip?: string;
  /** Whether the action succeeded; undefined when the source has no verdict. */
  success?: boolean;
}

export interface EventSourceStyle {
  border: string;
  iconBg: string;
  iconText: string;
  bg: string;
}

/**
 * Declarative event source contract: registering a new source here automatically
 * wires it into parallel fetching, partial-failure tracking, interactive filter
 * chips, row rendering, and event counts.
 */
export interface EventSourceDefinition {
  id: UnifiedSource;
  labelKey: string;
  failedLabelKey: string;
  icon: LucideIcon;
  style: EventSourceStyle;
  fetch: () => Promise<UnifiedEvent[]>;
}

/**
 * Declarative sub-tab contract for the Events workspace. Adding a new module
 * tab only requires appending an entry to the tab registry.
 */
export interface EventsTabDefinition {
  id: EventsTab;
  labelKey: string;
  icon: LucideIcon;
  render: () => ReactNode;
}
