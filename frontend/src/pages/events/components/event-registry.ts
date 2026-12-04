import { AlertTriangle, ListTodo, Zap } from "lucide-react";
import { api } from "@/lib/api";
import { paths } from "@/lib/api-paths";
import { firstArray } from "@/lib/envelope";
import type { Task } from "@/types/task";
import type { EventSourceDefinition, TimelineEvent, UnifiedEvent, UnifiedSource } from "./types";
import { mergeEvents, type AlertLike } from "./merge-events";

export const EVENT_SOURCES: readonly EventSourceDefinition[] = [
  {
    id: "timeline",
    labelKey: "events.source_timeline",
    failedLabelKey: "events.failed_source_ops",
    icon: Zap,
    style: {
      border: "border-l-info",
      iconBg: "bg-info/15",
      iconText: "text-info-ink",
      bg: "",
    },
    fetch: async () => {
      const res = await api.get(paths.timeline.data("page=1"));
      const items = firstArray(res, ["events", "data", "Events"]) as TimelineEvent[];
      return mergeEvents(items, [], []);
    },
  },
  {
    id: "task",
    labelKey: "events.source_task",
    failedLabelKey: "events.failed_source_tasks",
    icon: ListTodo,
    style: {
      border: "border-l-chart-6",
      iconBg: "bg-chart-6/15",
      iconText: "text-chart-6",
      bg: "bg-chart-6/[0.03]",
    },
    fetch: async () => {
      const res = await api.get(paths.tasks.list("page=1&pageSize=50"));
      const items = firstArray(res, ["tasks", "data", "Tasks"]) as Task[];
      return mergeEvents([], items, []);
    },
  },
  {
    id: "alert",
    labelKey: "events.source_alert",
    failedLabelKey: "events.failed_source_notifications",
    icon: AlertTriangle,
    style: {
      border: "border-l-destructive",
      iconBg: "bg-destructive/15",
      iconText: "text-destructive-ink",
      bg: "bg-destructive/[0.03]",
    },
    fetch: async () => {
      const res = await api.get(paths.notifications.list("page=1&pageSize=50"));
      const items = firstArray(res, ["notifications", "data"]) as AlertLike[];
      return mergeEvents([], [], items);
    },
  },
];

const SOURCE_BY_ID = new Map<UnifiedSource, EventSourceDefinition>(
  EVENT_SOURCES.map((src) => [src.id, src]),
);

export function getEventSource(id: UnifiedSource): EventSourceDefinition {
  return SOURCE_BY_ID.get(id) ?? EVENT_SOURCES[0];
}

export interface FetchedEventStream {
  events: UnifiedEvent[];
  failedSourceIds: UnifiedSource[];
  partialFailureLabels: string[];
}

/**
 * Fetches every registered source in parallel, merges and sorts newest-first,
 * and reports any individual source failures without hiding the rest.
 */
export async function fetchRegisteredEventSources(
  sources: readonly EventSourceDefinition[],
  t: (key: string) => string,
): Promise<FetchedEventStream> {
  const settled = await Promise.allSettled(sources.map((src) => src.fetch()));
  const failedSourceIds: UnifiedSource[] = [];
  const partialFailureLabels: string[] = [];
  const combined: UnifiedEvent[] = [];

  settled.forEach((result, idx) => {
    const src = sources[idx];
    if (result.status === "fulfilled") {
      combined.push(...result.value);
    } else {
      failedSourceIds.push(src.id);
      partialFailureLabels.push(t(src.failedLabelKey));
    }
  });

  if (sources.length > 0 && failedSourceIds.length === sources.length) {
    throw new Error(t("events.load_failed"));
  }

  combined.sort((a, b) => {
    const at = a.at ? new Date(a.at).getTime() : 0;
    const bt = b.at ? new Date(b.at).getTime() : 0;
    return bt - at;
  });

  return { events: combined, failedSourceIds, partialFailureLabels };
}

function escapeCsvCell(value: string): string {
  if (/[",\r\n]/.test(value)) {
    return `"${value.replace(/"/g, '""')}"`;
  }
  return value;
}

export function serializeEventsToCsv(events: readonly UnifiedEvent[]): string {
  const header = ["id", "at", "source", "kind", "status", "agentId", "title", "detail"];
  const lines = [header.join(",")];
  for (const ev of events) {
    lines.push(
      [
        ev.id,
        ev.at,
        ev.source,
        ev.kind,
        ev.status ?? "",
        ev.agentId ?? "",
        ev.title,
        ev.detail,
      ]
        .map((v) => escapeCsvCell(String(v)))
        .join(","),
    );
  }
  return lines.join("\n");
}

export function serializeEventsToJson(events: readonly UnifiedEvent[]): string {
  return JSON.stringify(events, null, 2);
}
