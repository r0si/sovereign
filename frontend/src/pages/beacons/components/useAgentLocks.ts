import { useCallback, useEffect, useRef } from "react";
import { toast } from "sonner";
import { api } from "@/lib/api";
import { paths } from "@/lib/api-paths";
import { useAppStore } from "@/lib/store";
import { useErrorToast } from "@/lib/hooks/useErrorToast";
import { useI18n } from "@/lib/i18n";

/** agent id -> username currently holding the collaboration lock. */
export type AgentLockMap = Record<string, string>;

// Server TTL is 15 min (agentLockTTL); re-lock well inside it so an actively
// viewed agent never lapses while the operator is still working. A crashed
// browser stops heartbeating and the lock expires, which is the intended
// recovery path.
const LOCK_HEARTBEAT_MS = 5 * 60 * 1000;

/**
 * Multi-operator collaboration actions for the agents list. The server owns the
 * truth (atomic conditional writes, admin force, tenant scoping); this hook is
 * the operator-facing half: acquire / release / take over, plus a heartbeat that
 * keeps MY locks alive. It also keeps the lock map it is given in sync
 * optimistically so the UI reflects the action before the WS confirmation.
 */
export function useAgentLocks({
  locks,
  setLocks,
}: {
  locks: AgentLockMap;
  setLocks: React.Dispatch<React.SetStateAction<AgentLockMap>>;
}) {
  const { t } = useI18n();
  const { toastError } = useErrorToast();
  const me = useAppStore((s) => s.currentUsername);
  const role = useAppStore((s) => s.currentUserRole);
  const isAdmin = role === "admin";

  // Heartbeat reads the latest locks without restarting its interval on every
  // WS-driven map change (a changing dependency would reset the timer and could
  // starve it under chatty events).
  const locksRef = useRef(locks);
  locksRef.current = locks;
  const meRef = useRef(me);
  meRef.current = me;

  const lock = useCallback(
    async (id: string, force = false): Promise<boolean> => {
      try {
        await api.post(paths.agents.collabLock(id, force));
        // Optimistic: the WS `agent_locked` event reconciles with the server's
        // authoritative holder. Only claim it for myself when I know who I am.
        if (me) setLocks((prev) => ({ ...prev, [id]: me }));
        toast.success(force ? t("agents.lock_taken_over") : t("agents.locked"));
        return true;
      } catch (e) {
        // 409 = someone else holds it; toastError surfaces the server's
        // "agent is locked by <user>" text so the operator knows who.
        toastError(e, "agents.lock_failed");
        return false;
      }
    },
    [me, setLocks, t, toastError],
  );

  const unlock = useCallback(
    async (id: string, force = false): Promise<boolean> => {
      try {
        await api.post(paths.agents.collabUnlock(id, force));
        setLocks((prev) => {
          const next = { ...prev };
          delete next[id];
          return next;
        });
        toast.success(t("agents.unlocked"));
        return true;
      } catch (e) {
        toastError(e, "agents.unlock_failed");
        return false;
      }
    },
    [setLocks, t, toastError],
  );

  useEffect(() => {
    if (!me) return;
    const timer = setInterval(() => {
      const current = locksRef.current;
      const holder = meRef.current;
      if (!holder) return;
      for (const [id, owner] of Object.entries(current)) {
        if (owner === holder) {
          // Renew; a transient failure is ignored (next tick retries, and the
          // server TTL leaves room). A real 409 means another operator forced a
          // takeover -- the WS event will drop it from the map.
          void api.post(paths.agents.collabLock(id)).catch(() => {});
        }
      }
    }, LOCK_HEARTBEAT_MS);
    return () => clearInterval(timer);
  }, [me]);

  return { me, isAdmin, lock, unlock };
}
