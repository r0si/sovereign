import { useCallback } from "react";
import type { NavigateFunction } from "react-router-dom";
import { toast } from "sonner";
import { api } from "@/lib/api";
import { paths } from "@/lib/api-paths";
import { copyTextAsync } from "@/lib/clipboard";
import { useErrorToast } from "@/lib/hooks/useErrorToast";
import { useInteractStore } from "@/lib/interact-store";
import { usePermissions } from "@/lib/hooks/usePermissions";
import type { Beacon } from "./types";
import type { AgentConfirmType } from "./useAgentModals";
import type { AgentMenuAction, AgentMenuPoint } from "./agent-menu-actions";
import { rebuildPayloadHref } from "@/lib/generate-query";

type TKey = (key: string, params?: Record<string, string | number>) => string;

interface MenuActionDeps {
  t: TKey;
  navigate: NavigateFunction;
  setSelectedAgentId: (id: string | null) => void;
  setMenuPoint: (p: AgentMenuPoint | null) => void;
  openQuickSleep: (beacon: Beacon) => void;
  openNotesEdit: (beacon: Beacon) => void;
  setConfirm: (c: { type: AgentConfirmType; id?: string; hostname?: string } | null) => void;
  // Collaboration: acquire / release / force-takeover the agent lock.
  lockAgent: (id: string, force?: boolean) => Promise<boolean>;
  unlockAgent: (id: string, force?: boolean) => Promise<boolean>;
}

function toastQueued(t: TKey) {
  toast.success(t("agents.detail_action_queued", { label: t("agents.screenshot") }));
}

/** Row/grid context-menu + quick-nav dispatch for the agents list. */
export function useAgentMenuAction(deps: MenuActionDeps) {
  const { t, navigate, setSelectedAgentId, setMenuPoint, openQuickSleep, openNotesEdit, setConfirm, lockAgent, unlockAgent } = deps;
  const { toastError } = useErrorToast();
  const { can, permissions } = usePermissions();
  const canReadFiles = permissions == null || can("files.read");
  const handleMenuAction = useCallback((action: AgentMenuAction, point: AgentMenuPoint) => {
    const id = point.beacon.id || "";
    switch (action) {
      case "interact":
      case "socks":
        useInteractStore.getState().open(id, { beacon: point.beacon });
        break;
      case "details":
        setSelectedAgentId(id);
        break;
      case "screenshot":
        api.post(paths.agents.screenshotTask(id))
          .then((d) => {
            const taskId = Number((d as { task_id?: number }).task_id);
            const queued = Number.isFinite(taskId) && taskId > 0;
            if (queued) useInteractStore.getState().revealTask(id, taskId);
            toastQueued(t);
          })
          .catch((e) => toastError(e, "agents.screenshot_failed"));
        break;
      case "beacon_now":
        api.post(paths.agents.cmd(id, "beacon_now"))
          .then((d) => {
            const taskId = Number((d as { task_id?: number }).task_id);
            const queued = Number.isFinite(taskId) && taskId > 0;
            if (queued) useInteractStore.getState().revealTask(id, taskId);
            toast.success(t("agents.beacon_now_queued"));
          })
          .catch((e) => toastError(e, "agents.beacon_now_failed"));
        break;
      case "rebuild": {
        if (!point.beacon.listener_id) toast.warning(t("agents.rebuild_no_listener"));
        navigate(rebuildPayloadHref(point.beacon));
        break;
      }
      case "sleep":
        openQuickSleep(point.beacon);
        break;
      case "notes":
        openNotesEdit(point.beacon);
        break;
      case "files":
        if (canReadFiles) navigate(`/beacons/${id}/files`);
        break;
      case "tokens":
        navigate(`/beacons/${id}/token`);
        break;
      case "screen":
        navigate(`/beacons/${id}/screen`);
        break;
      case "copy_id":
        void copyTextAsync(id)
          .then((ok) => ok ? toast.success(t("agents.detail_copied")) : toast.error(t("agents.detail_copy_failed")));
        break;
      case "lock":
        void lockAgent(id);
        break;
      case "unlock":
        void unlockAgent(id);
        break;
      case "force_lock":
        void lockAgent(id, true);
        break;
      case "kill":
        setConfirm({ type: "kill", id, hostname: point.beacon.hostname || id });
        break;
      case "uninstall":
        setConfirm({ type: "uninstall", id, hostname: point.beacon.hostname || id });
        break;
      case "delete":
        setConfirm({ type: "delete", id, hostname: point.beacon.hostname || id });
        break;
    }
    setMenuPoint(null);
  }, [canReadFiles, t, openQuickSleep, openNotesEdit, navigate, setConfirm, setMenuPoint, setSelectedAgentId, toastError, lockAgent, unlockAgent]);

  const handleQuickNav = useCallback((beacon: Beacon, view: "shell" | "files" | "screen") => {
    const id = beacon.id || "";
    if (!id || (view === "files" && !canReadFiles)) return;
    navigate(`/beacons/${id}/${view}`);
  }, [canReadFiles, navigate]);

  return { handleMenuAction, handleQuickNav };
}
