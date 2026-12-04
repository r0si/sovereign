import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";

export interface TimelineEvent {
  id?: string;
  timestamp?: string;
  type?: string;
  title?: string;
  description?: string;
  username?: string;
  agent_id?: string;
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
  href?: string;
  status?: string;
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
