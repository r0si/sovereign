import { describe, expect, it } from "vitest";
import { Activity, Bell } from "lucide-react";
import {
  fetchRegisteredEventSources,
  serializeEventsToCsv,
  serializeEventsToJson,
} from "./event-registry";
import type { EventSourceDefinition, UnifiedEvent } from "./types";

const t = (key: string) => key;

function makeSource(
  id: "timeline" | "task" | "alert",
  fetch: () => Promise<UnifiedEvent[]>,
): EventSourceDefinition {
  return {
    id,
    labelKey: `events.source_${id}`,
    failedLabelKey: `events.failed_${id}`,
    icon: id === "alert" ? Bell : Activity,
    style: { border: "", iconBg: "", iconText: "", bg: "" },
    fetch,
  };
}

describe("fetchRegisteredEventSources", () => {
  it("merges and sorts all registered sources newest-first and reports partial failures", async () => {
    const sources: EventSourceDefinition[] = [
      makeSource("timeline", async () => [
        { id: "tl-1", at: "2026-01-01T10:00:00Z", source: "timeline", kind: "up", title: "up", detail: "" },
      ]),
      makeSource("task", async () => {
        throw new Error("boom");
      }),
      makeSource("alert", async () => [
        { id: "alert-1", at: "2026-01-01T11:00:00Z", source: "alert", kind: "warn", title: "warn", detail: "disk" },
      ]),
    ];

    const res = await fetchRegisteredEventSources(sources, t);
    expect(res.events.map((e) => e.id)).toEqual(["alert-1", "tl-1"]);
    expect(res.failedSourceIds).toEqual(["task"]);
    expect(res.partialFailureLabels).toEqual(["events.failed_task"]);
  });

  it("throws when every registered source fails", async () => {
    const sources: EventSourceDefinition[] = [
      makeSource("timeline", async () => {
        throw new Error("fail-1");
      }),
      makeSource("alert", async () => {
        throw new Error("fail-2");
      }),
    ];

    await expect(fetchRegisteredEventSources(sources, t)).rejects.toThrow("events.load_failed");
  });
});

describe("event serialization", () => {
  it("exports valid CSV with proper quoting and valid JSON", () => {
    const events: UnifiedEvent[] = [
      {
        id: "task-1",
        at: "2026-01-01T10:00:00Z",
        source: "task",
        kind: "shell",
        status: "completed",
        agentId: "agent-1",
        title: "shell",
        detail: 'echo "hello, world"',
      },
    ];
    const csv = serializeEventsToCsv(events);
    expect(csv.split("\n")).toHaveLength(2);
    expect(csv).toContain('"echo ""hello, world"""');

    const json = JSON.parse(serializeEventsToJson(events)) as UnifiedEvent[];
    expect(json).toHaveLength(1);
    expect(json[0].id).toBe("task-1");
  });
});
