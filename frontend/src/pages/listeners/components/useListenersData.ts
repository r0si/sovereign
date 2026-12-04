import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { toast } from "sonner";
import { api } from "@/lib/api";
import { paths } from "@/lib/api-paths";
import { fetchAllAgents } from "@/lib/agents";
import { firstArray, normalizeListEnvelope } from "@/lib/envelope";
import { useApiResource } from "@/lib/hooks/useApiResource";
import { useErrorToast } from "@/lib/hooks/useErrorToast";
import { POLL } from "@/lib/polling";
import { useWS } from "@/lib/wsContext";
import { useI18n } from "@/lib/i18n";
import type { CreateListenerForm, EditListenerForm, Listener } from "./types";
import { emptyCreateForm, emptyEditForm, isTLSScheme } from "./types";
import {
  appendHealthSamples,
  indexListenerHealth,
  type HealthSample,
  type ListenerHealth,
} from "@/lib/listener-health";

export function useListenersData() {
  const { t } = useI18n();
  const { toastError } = useErrorToast();
  const { subscribe } = useWS();
  const [agentCountMap, setAgentCountMap] = useState<Record<string, number>>({});
  const [agentCountError, setAgentCountError] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const [healthHistory, setHealthHistory] = useState<Record<string, HealthSample[]>>({});

  const { data: listenersData, loading, error, setError, refresh: loadListeners } = useApiResource<Listener[]>({
    fetcher: async () => {
      const data = await api.get(paths.listeners.list);
      return normalizeListEnvelope(data, ["data", "listeners", "Listeners"]) as Listener[];
    },
    retainOnError: false,
    toastThrottleMs: POLL.toastThrottle,
    errorMessage: t("listeners.toast_load_failed"),
  });
  const listeners = listenersData ?? [];

  const {
    data: healthData,
    loading: healthLoading,
    error: healthError,
    refresh: loadHealth,
  } = useApiResource<ListenerHealth[]>({
    fetcher: async (signal) => {
      const data = await api.get(paths.circuitBreaker.detail, { signal });
      return firstArray(data, ["listeners", "data"]) as ListenerHealth[];
    },
    pollMs: POLL.listeners,
    errorMessage: t("listeners.health_load_failed"),
  });

  const healthByTarget = useMemo(
    () => indexListenerHealth(healthData ?? []),
    [healthData],
  );

  // Client-side history: the API only returns the latest probe state, so we
  // accumulate samples on each poll tick to drive the health sparkline.
  useEffect(() => {
    if (!healthData) return;
    const map = indexListenerHealth(healthData);
    setHealthHistory((prev) => appendHealthSamples(prev, map));
  }, [healthData]);

  const resetHealth = useCallback(
    async (listenerId: string) => {
      if (!listenerId) return;
      try {
        await api.post(paths.circuitBreaker.reset(listenerId));
        toast.success(t("listeners.reset_health_ok"));
        await loadHealth();
      } catch (e) {
        toastError(e, "listeners.reset_health_failed");
      }
    },
    [loadHealth, t, toastError],
  );

  const createListener = useCallback(
    async (form: CreateListenerForm) => {
      if (!form.name || !form.host || !form.port) {
        toast.error(t("listeners.toast_name_host_port_required"));
        return false;
      }
      setCreating(true);
      try {
        const tlsScheme = isTLSScheme(form.protocol || form.type);
        const data = await api.postJson(paths.listeners.list, {
          name: form.name,
          type: form.type,
          host: form.host,
          port: parseInt(form.port, 10) || 0,
          scheme: form.protocol,
          tags: form.tags,
          color: form.color,
          // Per-listener malleable profile: empty inherits the server-wide
          // one, and the server validates that a named file exists.
          malleable_profile: form.malleable_profile.trim(),
          // Only meaningful for https/tls listeners; the server rejects the
          // knobs on any other scheme instead of ignoring them silently.
          ...(tlsScheme
            ? {
                client_ca_file: form.client_ca_file.trim(),
                require_client_cert: form.require_client_cert,
                min_tls_version: form.min_tls_version,
              }
            : {}),
        });
        if (data && data.success === false) {
          toast.error((data.error as string) || t("listeners.toast_unknown_error"));
          return false;
        }
        await loadListeners();
        toast.success(t("listeners.toast_created"));
        return true;
      } catch (e) {
        // 4xx validation messages (e.g. "require_client_cert needs a client
        // CA") are more useful than the generic failure toast.
        toast.error(e instanceof Error && e.message ? e.message : t("listeners.toast_create_failed"));
        return false;
      } finally {
        setCreating(false);
      }
    },
    [loadListeners, t],
  );

  const updateListener = useCallback(
    async (id: string, form: EditListenerForm) => {
      if (!id || !form.name || !form.host || !form.port) {
        toast.error(t("listeners.toast_name_host_port_required"));
        return false;
      }
      try {
        const tlsScheme = isTLSScheme(form.protocol || form.type);
        await api.putJson(paths.listeners.one(id), {
          name: form.name,
          type: form.type,
          host: form.host,
          port: parseInt(form.port, 10) || 0,
          protocol: form.protocol,
          notes: form.notes,
          tags: form.tags,
          color: form.color,
          malleable_profile: form.malleable_profile.trim(),
          // Always sent explicitly: moving an https/tls listener to another
          // scheme must clear the per-listener TLS posture instead of leaving
          // a stale override the server then refuses to serve.
          client_ca_file: tlsScheme ? form.client_ca_file.trim() : "",
          require_client_cert: tlsScheme ? form.require_client_cert : false,
          min_tls_version: tlsScheme ? form.min_tls_version : "",
        });
        await loadListeners();
        toast.success(t("listeners.toast_updated"));
        return true;
      } catch (e) {
        toast.error(e instanceof Error && e.message ? e.message : t("listeners.toast_update_failed"));
        return false;
      }
    },
    [loadListeners, t],
  );

  const toggleListener = useCallback(
    async (listener: Listener) => {
      const id = listener.id || "";
      if (!id) return;
      const enabled = !(listener.enabled === true);
      try {
        if (enabled) {
          await api.postJson(paths.listeners.enable(id), {});
        } else {
          await api.postJson(paths.listeners.disable(id), {});
        }
        await loadListeners();
        toast.success(enabled ? t("listeners.toast_enabled") : t("listeners.toast_disabled"));
      } catch (e) {
        toastError(e, "listeners.toast_toggle_failed");
      }
    },
    [loadListeners, t, toastError],
  );

  const deleteListener = useCallback(
    async (id: string) => {
      if (!id) return;
      try {
        await api.del(paths.listeners.one(id));
        await loadListeners();
        toast.success(t("listeners.toast_deleted"));
      } catch (e) {
        toastError(e, "listeners.toast_delete_failed");
      }
    },
    [loadListeners, t, toastError],
  );

  // Agent counts come from the FULL fleet (paged fetch; a single request can
  // never return more than the server's 100-row page cap). t rotates on
  // locale switch, so keep it in a ref and run this effect once on mount.
  // Named tRef (not a longer camelCase) so the i18n checker's
  // tRef.current("key") usage pattern recognizes the lookup.
  const tRef = useRef(t);
  tRef.current = t;

  useEffect(() => {
    const controller = new AbortController();
    fetchAllAgents(controller.signal)
      .then((agents) => {
        const map: Record<string, number> = {};
        agents.forEach((a) => {
          const lid = String(a.listener_id ?? "");
          if (lid && lid !== "0") map[lid] = (map[lid] || 0) + 1;
        });
        setAgentCountMap(map);
        setAgentCountError(null);
      })
      .catch((e: unknown) => {
        if (controller.signal.aborted) return;
        setAgentCountMap({});
        setAgentCountError(e instanceof Error ? e.message : tRef.current("listeners.agent_count_failed"));
      });
    return () => controller.abort();
  }, []);

  // Live registry updates: refresh when another operator changes a listener
  // or when the WS reconnects (sync snapshot).
  useEffect(() => {
    const unsub = subscribe((msg) => {
      if (msg.type === "listener_update" || msg.type === "sync") {
        loadListeners();
      }
    });
    return unsub;
  }, [subscribe, loadListeners]);

  return {
    listeners,
    loading,
    error,
    setError,
    agentCountMap,
    agentCountError,
    healthByTarget,
    healthLoading,
    healthError,
    healthHistory,
    creating,
    loadListeners,
    resetHealth,
    createListener,
    updateListener,
    toggleListener,
    deleteListener,
    emptyCreateForm,
    emptyEditForm,
  };
}
