import { describe, expect, it } from "vitest";
import { countEventSources, filterUnified, mergeEvents } from "./merge-events";

describe("mergeEvents", () => {
  it("reads the timeline wire fields the server actually sends", () => {
    // GET /api/timeline/data sends action/details/user/ip/agent_name/success -
    // not title/description. Reading only the latter left every row showing a
    // bare "audit" with an empty body, which hid who did what.
    const merged = mergeEvents(
      [{
        id: 7,
        timestamp: "2026-01-01T10:00:00Z",
        type: "audit",
        action: "listener_create",
        details: "ps-local-8443 http",
        user: "admin",
        ip: "10.0.0.5",
        agent_id: "agent-1",
        agent_name: "WIN-DEV",
        success: true,
      }],
      [],
      [],
    );
    expect(merged[0]).toMatchObject({
      source: "timeline",
      kind: "audit",
      title: "listener_create",
      detail: "ps-local-8443 http",
      user: "admin",
      ip: "10.0.0.5",
      agentName: "WIN-DEV",
      status: "success",
      success: true,
    });
  });

  it("reports a failed audit action as failed", () => {
    const merged = mergeEvents(
      [{ id: 8, timestamp: "2026-01-01T10:00:00Z", type: "audit", action: "login", success: false }],
      [],
      [],
    );
    expect(merged[0].status).toBe("failed");
    expect(merged[0].success).toBe(false);
  });

  it("leaves success undefined when the source carries no verdict", () => {
    // An alert has no success flag; rendering it as "failed" would be a lie.
    const merged = mergeEvents(
      [],
      [],
      [{ id: 3, type: "task_failed", title: "fail", message: "boom", created_at: "2026-01-01T11:00:00Z" }],
    );
    expect(merged[0].success).toBeUndefined();
  });

  it("falls back to legacy title/description for an older server", () => {
    const merged = mergeEvents(
      [{ id: "1", timestamp: "2026-01-01T10:00:00Z", type: "agent_online", title: "up", description: "body" }],
      [],
      [],
    );
    expect(merged[0].title).toBe("up");
    expect(merged[0].detail).toBe("body");
  });

  it("shows a task's command as the title and its output as the detail", () => {
    const merged = mergeEvents(
      [],
      [{
        id: 2, agent_id: "a", type: "shell", command: "whoami", status: "completed",
        result: "nt authority\\system", error: "", created_by: "", claimed_by: "",
        claimed_at: "", created_at: "2026-01-01T12:00:00Z", updated_at: "",
      }],
      [],
    );
    expect(merged[0].title).toBe("whoami");
    expect(merged[0].detail).toContain("nt authority");
  });

  it("sorts mixed sources newest first", () => {
    const merged = mergeEvents(
      [{ id: "1", timestamp: "2026-01-01T10:00:00Z", type: "agent_online", title: "up" }],
      [{ id: 2, agent_id: "a", type: "shell", command: "whoami", status: "completed", result: "", error: "", created_by: "", claimed_by: "", claimed_at: "", created_at: "2026-01-01T12:00:00Z", updated_at: "" }],
      [{ id: 3, type: "task_failed", title: "fail", message: "boom", created_at: "2026-01-01T11:00:00Z" }],
    );
    expect(merged.map((e) => e.source)).toEqual(["task", "alert", "timeline"]);
  });
});

describe("filterUnified", () => {
  it("filters by source and query", () => {
    const events = mergeEvents(
      [{ id: "1", timestamp: "2026-01-01T10:00:00Z", type: "agent_online", title: "beacon up" }],
      [],
      [{ id: 3, type: "task_failed", title: "fail", message: "boom", created_at: "2026-01-01T11:00:00Z" }],
    );
    expect(filterUnified(events, "alert", "").length).toBe(1);
    expect(filterUnified(events, "all", "beacon").map((e) => e.source)).toEqual(["timeline"]);
  });

  it("filters to one session when agentId is set", () => {
    const events = mergeEvents(
      [{ id: "1", timestamp: "2026-01-01T10:00:00Z", type: "agent_online", title: "up", agent_id: "aaa" }],
      [{ id: 2, agent_id: "bbb", type: "shell", command: "whoami", status: "completed", result: "", error: "", created_by: "", claimed_by: "", claimed_at: "", created_at: "2026-01-01T12:00:00Z", updated_at: "" }],
      [],
    );
    expect(filterUnified(events, "all", "", "aaa")).toHaveLength(1);
    expect(filterUnified(events, "all", "", "bbb")[0].source).toBe("task");
    expect(filterUnified(events, "all", "")).toHaveLength(2);
  });
  it("filters by time window relative to nowMs", () => {
    const nowMs = Date.parse("2026-01-01T12:00:00Z");
    const events = mergeEvents(
      [
        { id: "1", timestamp: "2026-01-01T11:55:00Z", type: "agent_online", title: "recent" },
        { id: "2", timestamp: "2026-01-01T11:20:00Z", type: "agent_online", title: "within-hour" },
        { id: "3", timestamp: "2025-12-30T00:00:00Z", type: "agent_online", title: "old" },
      ],
      [],
      [],
    );
    expect(filterUnified(events, "all", "", null, "15m", nowMs).map((e) => e.title)).toEqual(["recent"]);
    expect(filterUnified(events, "all", "", null, "1h", nowMs).map((e) => e.title)).toEqual(["recent", "within-hour"]);
    expect(filterUnified(events, "all", "", null, "all", nowMs)).toHaveLength(3);
  });
});

describe("countEventSources", () => {
  it("counts the merged stream, including live rows", () => {
    const polled = mergeEvents(
      [{ id: "1", timestamp: "2026-01-01T10:00:00Z", type: "agent_online", title: "up" }],
      [],
      [],
    );
    const live = { ...polled[0], id: "task-live", source: "task" as const };
    expect(countEventSources([...polled, live])).toEqual({ timeline: 1, task: 1, alert: 0 });
  });
});
