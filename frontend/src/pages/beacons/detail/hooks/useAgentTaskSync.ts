import { useEffect, useRef } from "react";
import { useWS } from "@/lib/wsContext";
import { useVisibleInterval } from "@/lib/hooks/useVisibleInterval";
import { POLL } from "@/lib/polling";
import type { AgentDetailResponse, TaskEntry } from "../components/agent-detail-utils";

interface TaskUpdateFrame {
  type: string;
  agent_id?: string | number;
  task_id?: number;
  task_type?: string;
  status?: string;
  created_at?: string;
  updated_at?: string;
  command?: string;
  created_by?: string;
  result?: string;
  error?: string;
  data?: Record<string, unknown>;
}

/** What one inbound frame means for a single agent's detail page. */
type FrameAction = "resync" | "reload" | "task" | "patch" | "ignore";

/**
 * Classifies a WebSocket frame for one agent detail page.
 *
 * `sync` is the reconnect snapshot the server sends on EVERY connect. It is
 * not agent-scoped, and its whole purpose is convergence: a client that was
 * disconnected (or closed for falling behind on a reliable event) must refetch
 * instead of assuming the events it missed were "nothing". Treating it as
 * ignore is how a lost terminal `task_update` used to leave a task spinning
 * until the operator reloaded the page by hand.
 */
export function frameAction(msg: { type?: string; agent_id?: unknown }, agentId: string): FrameAction {
  if (msg.type === "sync") return "resync";
  if (String(msg.agent_id ?? "") !== agentId) return "ignore";
  if (msg.type === "agent_online" || msg.type === "agent_offline") return "reload";
  if (msg.type === "task_update") return "task";
  if (msg.type === "agent_data_update") return "patch";
  return "ignore";
}

/**
 * Reconciles the periodic full-detail refresh with live WS events so busy
 * agents do not trigger a full-detail refetch per task_update:
 *
 * - sync (reconnect) -> immediate throttled full reload
 * - task_update -> merge status/preview into the local task list (no refetch)
 * - agent_online / agent_offline -> throttled full reload
 * - agent_data_update -> merge payload into the local agent record
 * - periodic 30s correction -> throttled full reload (drift guard)
 */
export function useAgentTaskSync(
  agentId: string,
  online: boolean,
  setData: React.Dispatch<React.SetStateAction<AgentDetailResponse | null>>,
  reloadThrottled: (background?: boolean) => void,
) {
  const { subscribe } = useWS();
  const seenTaskIdsRef = useRef<Set<number>>(new Set());

  useEffect(() => {
    if (!agentId) return;
    return subscribe((msg) => {
      switch (frameAction(msg, agentId)) {
        case "resync":
        case "reload":
          reloadThrottled();
          return;
        case "patch": {
          const patch = (msg as { data?: Record<string, unknown> }).data;
          if (!patch) return;
          setData((prev) =>
            prev ? { ...prev, agent: { ...(prev.agent || {}), ...patch } } : prev,
          );
          return;
        }
        case "task":
          setData((prev) => (prev ? applyTaskUpdate(prev, msg as TaskUpdateFrame, seenTaskIdsRef.current) : prev));
          return;
        default:
          return;
      }
    });
  }, [agentId, subscribe, setData, reloadThrottled]);

  // Periodic correction: incremental merges can drift from server truth
  // (cancel/rerun/queueing outside this session), so re-sync on a timer —
  // paused while the tab is hidden (catch-up tick on return).
  useVisibleInterval(() => reloadThrottled(), online ? POLL.taskCorrection : 0);
}

/** Pure merge of one task_update frame into a detail snapshot. */
export function applyTaskUpdate(
  prev: AgentDetailResponse,
  frame: TaskUpdateFrame,
  seenTaskIds?: Set<number>,
): AgentDetailResponse {
  const taskId = Number(frame.task_id);
  if (!Number.isFinite(taskId) || taskId <= 0) return prev;

  const tasks = prev.tasks || [];
  const idx = tasks.findIndex((t) => Number(t.id ?? t.ID) === taskId);

  if (prev.tasks_redacted) {
    const now = new Date().toISOString();
    if (idx >= 0) {
      const existing = tasks[idx];
      const status = frame.status || existing.status;
      const updatedAt = frame.updated_at || existing.updated_at || existing.UpdatedAt || now;
      if (status === existing.status && updatedAt === (existing.updated_at || existing.UpdatedAt)) return prev;
      const updated: TaskEntry = {
        id: existing.id ?? existing.ID,
        status,
        created_at: existing.created_at ?? existing.CreatedAt,
        updated_at: updatedAt,
      };
      const next = [...tasks];
      next[idx] = updated;
      return { ...prev, tasks: next };
    }

    if (seenTaskIds?.has(taskId)) return prev;
    const entry: TaskEntry = {
      id: taskId,
      status: frame.status ?? "pending",
      created_at: frame.created_at || now,
      updated_at: frame.updated_at || now,
    };
    if (seenTaskIds) {
      seenTaskIds.add(taskId);
      if (seenTaskIds.size > 2000) {
        const ids = Array.from(seenTaskIds);
        seenTaskIds.clear();
        for (const kept of ids.slice(-1000)) seenTaskIds.add(kept);
      }
    }
    return { ...prev, tasks: [entry, ...tasks] };
  }

  if (idx >= 0) {
    const existing = tasks[idx];
    const statusChanged = Boolean(frame.status) && frame.status !== existing.status;
    const resultFilled = Boolean(frame.result) && !existing.result;
    const errorFilled = Boolean(frame.error) && !existing.error;
    if (!statusChanged && !resultFilled && !errorFilled) return prev;

    const updated: TaskEntry = { ...existing };
    if (frame.status) updated.status = frame.status;
    // Only fill a missing result — full server results must not be replaced
    // by the truncated WS preview.
    if (resultFilled) updated.result = frame.result;
    if (errorFilled) updated.error = frame.error;

    const next = [...tasks];
    next[idx] = updated;

    const stats = adjustStats(prev, existing.status, frame.status);
    return stats ? { ...prev, ...stats, tasks: next } : { ...prev, tasks: next };
  }

  // Brand-new task: prepend a minimal record so it shows up instantly.
  // A task already prepended once (id in seenTaskIds) is never re-inserted,
  // so replayed/duplicate frames cannot inflate the list or the counters.
  if (seenTaskIds?.has(taskId)) return prev;
  const entry: TaskEntry = {
    id: taskId,
    type: frame.task_type,
    status: frame.status ?? "pending",
    command: frame.command,
    created_by: frame.created_by,
    result: frame.result,
    error: frame.error,
    created_at: new Date().toISOString(),
  };
  const stats = adjustStats(prev, undefined, frame.status);
  if (seenTaskIds) {
    seenTaskIds.add(taskId);
    // Cap at 2000 to prevent unbounded memory growth on long-lived pages.
    if (seenTaskIds.size > 2000) {
      const ids = Array.from(seenTaskIds);
      seenTaskIds.clear();
      for (const id of ids.slice(-1000)) seenTaskIds.add(id);
    }
  }
  return { ...prev, ...stats, tasks: [entry, ...tasks] };
}

function adjustStats(
  prev: AgentDetailResponse,
  before: string | undefined,
  after: string | undefined,
): Partial<AgentDetailResponse> | null {
  if (!after || before === after) return null;
  const stats: Partial<AgentDetailResponse> = {};
  if (!before) {
    stats.total_tasks = (prev.total_tasks ?? prev.tasks?.length ?? 0) + 1;
    if (after === "pending") stats.pending_tasks = (prev.pending_tasks ?? 0) + 1;
    if (after === "failed") stats.failed_tasks = (prev.failed_tasks ?? 0) + 1;
    if (after === "completed") stats.completed_tasks = (prev.completed_tasks ?? 0) + 1;
    return stats;
  }
  const dec = (k: "pending_tasks" | "completed_tasks" | "failed_tasks") =>
    Math.max(0, (prev[k] ?? 0) - 1);
  const inc = (k: "pending_tasks" | "completed_tasks" | "failed_tasks") =>
    (prev[k] ?? 0) + 1;
  switch (after) {
    case "pending":
      stats.pending_tasks = inc("pending_tasks");
      if (before === "completed") stats.completed_tasks = dec("completed_tasks");
      if (before === "failed") stats.failed_tasks = dec("failed_tasks");
      break;
    case "completed":
      stats.completed_tasks = inc("completed_tasks");
      if (before === "pending") stats.pending_tasks = dec("pending_tasks");
      if (before === "failed") stats.failed_tasks = dec("failed_tasks");
      break;
    case "failed":
      stats.failed_tasks = inc("failed_tasks");
      if (before === "pending") stats.pending_tasks = dec("pending_tasks");
      if (before === "completed") stats.completed_tasks = dec("completed_tasks");
      break;
    default:
      return null;
  }
  return stats;
}