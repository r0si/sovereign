
import { useCallback, useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { api } from "@/lib/api";
import { paths } from "@/lib/api-paths";
import { useVisibleInterval } from "@/lib/hooks/useVisibleInterval";
import { useErrorToast } from "@/lib/hooks/useErrorToast";
import { nowTime } from "@/lib/utils";
import { useWS } from "@/lib/wsContext";
import { dataUrlToBlob, dataUrlToBlobUrl, revokeBlobUrl } from "@/lib/screenImage";
import { parseRect, useFrameCompositor, type Rect } from "@/lib/screenCompositor";
import { downloadBlob } from "@/lib/download";

type TKey = (key: string, params?: Record<string, string | number>) => string;

export type MonitorStatus = "connected" | "offline" | "capturing" | "waiting";
export type CaptureStatus = "waiting" | "capturing" | "error";
export type ScreenQuality = "low" | "medium" | "high";
export type BusyAction = "start" | "stop" | "capture" | "window" | null;

export interface ScreenshotItem {
  id: string;
  data: string;
  timestamp: string;
  width?: number;
  height?: number;
  window_name: string;
}

interface ScreenshotResponse {
  image?: string;
  data?: string;
  screenshot?: string;
  width?: number;
  height?: number;
  window_name?: string;
  capture_id?: string;
  captured_at?: string;
}

interface TaskResponse { task_id?: number | string }
interface TaskStatusResponse { status?: string; error?: string; result?: string }

const GALLERY_CAP = 48;
const TASK_TIMEOUT_MS = 90_000;

function delay(ms: number, signal?: AbortSignal) {
  return new Promise<void>((resolve, reject) => {
    if (signal?.aborted) {
      reject(new DOMException("The operation was aborted", "AbortError"));
      return;
    }
    const timer = window.setTimeout(() => {
      signal?.removeEventListener("abort", onAbort);
      resolve();
    }, ms);
    const onAbort = () => {
      window.clearTimeout(timer);
      signal?.removeEventListener("abort", onAbort);
      reject(new DOMException("The operation was aborted", "AbortError"));
    };
    signal?.addEventListener("abort", onAbort, { once: true });
  });
}

function frameDataUrl(value: string, mime = "image/png") {
  if (value.startsWith("data:")) return value;
  const detectedMime = value.startsWith("/9j/") ? "image/jpeg" : mime;
  return `data:${detectedMime};base64,${value}`;
}

interface ScreenMonitorOpts {
  interval: number;
  quality: ScreenQuality;
  autoRefresh: boolean;
  t: TKey;
}

/**
 * Screen capture state machine: live monitor start/stop, on-demand captures,
 * WS frame ingest with rAF coalescing, capped gallery, title trigger, and
 * lightbox/download helpers. Settings (interval/quality/autoRefresh) stay
 * with the caller and are read live via a ref.
 */
export function useScreenMonitor(agentId: string, opts: ScreenMonitorOpts) {
  const { t } = opts;
  const optsRef = useRef(opts);
  optsRef.current = opts;

  const { subscribe } = useWS();
  const { toastError } = useErrorToast();
  // Accumulates damage patches onto the last full frame.
  const compositor = useFrameCompositor();

  const [monitoring, setMonitoring] = useState(false);
  const [monitoringStatus, setMonitoringStatus] = useState<MonitorStatus>("waiting");
  const [status, setStatus] = useState<CaptureStatus>("waiting");
  const [busyAction, setBusyAction] = useState<BusyAction>(null);
  // Sync check-and-set mirror of busyAction: two clicks in the same frame
  // both read stale `null` state (TOCTOU) and would double-dispatch.
  const busyRef = useRef<BusyAction>(null);
  const tryClaimBusy = useCallback((kind: Exclude<BusyAction, null>) => {
    if (!agentId || busyRef.current) return false;
    busyRef.current = kind;
    setBusyAction(kind);
    return true;
  }, [agentId]);
  const releaseBusy = useCallback(() => {
    busyRef.current = null;
    // No mounted guard: React 18+ silently ignores post-unmount setState,
    // and guarding would capture mountedRef into a []-dep callback.
    setBusyAction(null);
  }, []);
  const [screenshot, setScreenshot] = useState<string | null>(null);
  const [screenshotGallery, setScreenshotGallery] = useState<ScreenshotItem[]>([]);
  const [lastUpdate, setLastUpdate] = useState("-");
  const [triggerOn, setTriggerOn] = useState(false);
  const [showModal, setShowModal] = useState(false);
  const [modalImage, setModalImage] = useState("");
  const [resolution, setResolution] = useState<{ width: number; height: number } | null>(null);
  const [wsLive, setWsLive] = useState(false);

  const monitoringRef = useRef(false);
  const mountedRef = useRef(true);
  const prevIdRef = useRef(agentId);
  const galleryIdRef = useRef(0);
  const frameSequenceRef = useRef(0);
  const lastFrameRef = useRef<string | null>(null);
  const lastCaptureIdRef = useRef<string | null>(null);
  const lastWsFrameAtRef = useRef(0);
  const captureBusyRef = useRef(false);
  const actionAbortRef = useRef<AbortController | null>(null);
  const frameRafRef = useRef<number | null>(null);
  const pendingFrameRef = useRef<Array<{ data: string; width?: number; height?: number; windowName: string; rect?: Rect | null }>>([]);

  type PendingFrame = { data: string; width?: number; height?: number; windowName: string; rect?: Rect | null };
  const applyFrame = useCallback(async (next: PendingFrame) => {
    if (next.data === lastFrameRef.current && !next.rect) return;

    lastFrameRef.current = next.data;
    // A damage patch is a fragment of the desktop, not a frame: composite it
    // onto the accumulated image before showing it, otherwise the viewer
    // would replace the picture with a 64 px corner.
    const rect = next.rect ?? null;
    const display = rect ? compositor.draw(next.data, rect) : Promise.resolve<string | null>(next.data);
    const resolved = await display;
    // null means the compositor could not show this input (a patch with no
    // base frame). Keep the current picture and wait for the next keyframe.
    if (!mountedRef.current || !resolved) return;
    // Viewer and gallery keep SEPARATE object URLs on purpose: the viewer
    // revokes its previous URL on every frame, which must not break the
    // gallery thumbnail of that same frame. (Two URLs to one Blob share
    // the bytes -- handles are cheap, no data is duplicated.)
    const sharedBlob = dataUrlToBlob(resolved);
    const blobUrl = sharedBlob ? URL.createObjectURL(sharedBlob) : dataUrlToBlobUrl(resolved);
    setScreenshot((prev) => { if (prev) revokeBlobUrl(prev); return blobUrl; });
    if (next.width && next.height) setResolution({ width: next.width, height: next.height });
    // Only a full frame is a capture. A patch is an incremental update, and one
    // gallery entry per patch flooded the capped gallery with near-identical
    // thumbnails and evicted the real screenshots.
    if (rect) return;
    const galleryBlobUrl = sharedBlob ? URL.createObjectURL(sharedBlob) : dataUrlToBlobUrl(resolved);
    setScreenshotGallery((previous) => {
      const nextGallery = [
        {
          id: String(++galleryIdRef.current),
          data: galleryBlobUrl,
          timestamp: nowTime(),
          width: next.width,
          height: next.height,
          window_name: next.windowName,
        },
        ...previous,
      ].slice(0, GALLERY_CAP);
      // Revoke evicted blob URLs to free memory
      if (previous.length >= GALLERY_CAP) {
        const evicted = previous.slice(GALLERY_CAP - 1);
        evicted.forEach((item) => revokeBlobUrl(item.data));
      }
      return nextGallery;
    });
  }, [compositor]);

  const commitFrame = useCallback((fullData: string, extras: { width?: number; height?: number; windowName: string; rect?: Rect | null }) => {
    // Patches are INCREMENTAL, so they queue: keeping only the newest pending
    // frame (the right rule for full frames) silently discarded every patch that
    // arrived within the same animation frame, leaving those regions stale until
    // the agent's next keyframe. A full frame supersedes everything queued
    // before it, because it repaints the whole stage.
    if (extras.rect) pendingFrameRef.current.push({ data: fullData, ...extras });
    else pendingFrameRef.current = [{ data: fullData, ...extras }];
    if (frameRafRef.current !== null) return;
    frameRafRef.current = requestAnimationFrame(() => {
      frameRafRef.current = null;
      const batch = pendingFrameRef.current;
      pendingFrameRef.current = [];
      if (batch.length === 0) return;
      // Applied in arrival order: a later patch carries later pixels.
      void batch
        .reduce((chain: Promise<void>, next) => chain.then(() => applyFrame(next)), Promise.resolve())
        .catch(() => {
          /* a frame that cannot be applied is skipped, never fatal */
        });
    });
  }, [applyFrame]);

  const recordFrame = useCallback((fullData: string, extras: { width?: number; height?: number; windowName: string; rect?: Rect | null }, live: boolean) => {
    frameSequenceRef.current += 1;
    setLastUpdate(nowTime());
    setStatus("waiting");
    if (live) {
      lastWsFrameAtRef.current = Date.now();
      if (monitoringRef.current) setMonitoringStatus("connected");
      setWsLive(true);
    }
    commitFrame(fullData, extras);
  }, [commitFrame]);

  const captureScreenshot = useCallback(async (showStatus = true, signal?: AbortSignal): Promise<boolean> => {
    const id = agentId;
    if (!id || captureBusyRef.current || signal?.aborted) return false;
    // WS main link: skip HTTP when WS is live and recent (staleAfter = max(5s, interval*2.5))
    const staleAfter = Math.max(5000, optsRef.current.interval * 2500);
    if (monitoringRef.current && Date.now() - lastWsFrameAtRef.current < staleAfter) {
      if (showStatus) setStatus("waiting");
      return false;
    }
    captureBusyRef.current = true;
    if (showStatus) {
      setStatus("capturing");
      setMonitoringStatus("capturing");
    }
    try {
      const data = await api.get<ScreenshotResponse>(paths.agents.screenshot(id, ""), { signal });
      const image = data.image || data.data || data.screenshot || "";
      if (!image) {
        if (showStatus) setStatus("error");
        return false;
      }

      const fullData = frameDataUrl(image);
      const captureId = data.capture_id || data.captured_at || fullData;
      if (captureId === lastCaptureIdRef.current) {
        if (showStatus) setStatus("waiting");
        return false;
      }
      lastCaptureIdRef.current = captureId;
      if (monitoringRef.current && captureId.startsWith("live-")) {
        // The HTTP fallback exposes the server's in-memory live frame. It is
        // proof that the stream is healthy, but not that WebSocket is healthy.
        setMonitoringStatus("connected");
      }
      recordFrame(fullData, {
        width: data.width,
        height: data.height,
        windowName: data.window_name || "Desktop",
      }, false);
      return true;
    } catch {
      if (signal?.aborted) return false;
      if (showStatus) {
        setStatus("error");
        if (monitoringRef.current) setMonitoringStatus("offline");
      }
      return false;
    } finally {
      captureBusyRef.current = false;
    }
  }, [agentId, recordFrame]);

  const waitForTask = useCallback(async (taskId: number | string, signal?: AbortSignal) => {
    const deadline = Date.now() + TASK_TIMEOUT_MS;
    while (mountedRef.current && !signal?.aborted && Date.now() < deadline) {
      const task = await api.get<TaskStatusResponse>(paths.agents.task(agentId, taskId), { signal });
      const taskStatus = String(task.status || "").toLowerCase();
      if (["completed", "success", "done"].includes(taskStatus)) return;
      if (["failed", "error", "cancelled"].includes(taskStatus)) {
        throw new Error(task.error || task.result || t("common.task_failed"));
      }
      await delay(1_000, signal);
    }
    if (signal?.aborted) return;
    throw new Error(t("screen.capture_timeout"));
  }, [agentId, t]);

  const requestFreshCapture = useCallback(async (kind: "capture" | "window") => {
    if (!tryClaimBusy(kind)) return;
    const actionAbort = new AbortController();
    actionAbortRef.current = actionAbort;
    const previousSequence = frameSequenceRef.current;
    setStatus("capturing");
    setMonitoringStatus("capturing");
    try {
      const endpoint = kind === "window" ? paths.agents.screenshotWindow(agentId) : paths.agents.screenshotTask(agentId);
      const queued = await api.post<TaskResponse>(endpoint, {}, { signal: actionAbort.signal });
      if (queued.task_id != null) await waitForTask(queued.task_id, actionAbort.signal);

      for (let attempt = 0; mountedRef.current && !actionAbort.signal.aborted && attempt < 12; attempt += 1) {
        if (frameSequenceRef.current > previousSequence) break;
        await captureScreenshot(false, actionAbort.signal);
        if (frameSequenceRef.current > previousSequence) break;
        await delay(500, actionAbort.signal);
      }
      if (actionAbort.signal.aborted) return;
      if (frameSequenceRef.current <= previousSequence) throw new Error(t("screen.capture_timeout"));
      setMonitoringStatus(monitoringRef.current ? "connected" : "waiting");
      toast.success(kind === "window" ? t("screen.window_capture_complete") : t("screen.capture_complete"));
    } catch (error) {
      if (actionAbort.signal.aborted) return;
      setStatus("error");
      setMonitoringStatus(monitoringRef.current ? "connected" : "waiting");
      toastError(error, "screen.capture_failed");
    } finally {
      if (actionAbortRef.current === actionAbort) actionAbortRef.current = null;
      releaseBusy();
    }
  }, [captureScreenshot, agentId, t, waitForTask, releaseBusy, tryClaimBusy, toastError]);

  const startMonitoring = useCallback(async () => {
    const { interval, quality } = optsRef.current;
    if (!tryClaimBusy("start")) return;
    const actionAbort = new AbortController();
    actionAbortRef.current = actionAbort;
    setMonitoringStatus("capturing");
    setStatus("waiting");
    try {
      await api.post(paths.agents.screenStart(agentId), { interval: String(interval), quality }, { signal: actionAbort.signal });
      monitoringRef.current = true;
      setMonitoring(true);
      setMonitoringStatus("waiting");
      toast.success(t("agents.screen_started"));
      void captureScreenshot(false, actionAbort.signal);
    } catch (error) {
      if (actionAbort.signal.aborted) return;
      monitoringRef.current = false;
      setMonitoring(false);
      setStatus("error");
      setMonitoringStatus("offline");
      toastError(error, "agents.screen_start_failed");
    } finally {
      if (actionAbortRef.current === actionAbort) actionAbortRef.current = null;
      releaseBusy();
    }
  }, [agentId, captureScreenshot, t, releaseBusy, tryClaimBusy, toastError]);

  const stopMonitoring = useCallback(async () => {
    if (!tryClaimBusy("stop")) return;
    const actionAbort = new AbortController();
    actionAbortRef.current = actionAbort;
    try {
      await api.post(paths.agents.screenStop(agentId), {}, { signal: actionAbort.signal });
      monitoringRef.current = false;
      setMonitoring(false);
      setWsLive(false);
      setMonitoringStatus("waiting");
      setStatus("waiting");
      toast.success(t("agents.screen_stopped"));
    } catch (error) {
      if (actionAbort.signal.aborted) return;
      toastError(error, "agents.screen_stop_failed");
    } finally {
      if (actionAbortRef.current === actionAbort) actionAbortRef.current = null;
      releaseBusy();
    }
  }, [agentId, t, releaseBusy, tryClaimBusy, toastError]);

  const startTitleTrigger = useCallback(async (matchRaw: string) => {
    const { interval } = optsRef.current;
    if (!agentId) return;
    const match = matchRaw.trim();
    if (!match) {
      toast.error(t("agents.screen_trigger_need_match"));
      return;
    }
    try {
      await api.post(paths.agents.screenTriggerStart(agentId), { match, interval: String(interval) });
      setTriggerOn(true);
      toast.success(t("agents.screen_trigger_started"));
    } catch (error) {
      toastError(error, "agents.trigger_failed");
    }
  }, [agentId, t, toastError]);

  const stopTitleTrigger = useCallback(async () => {
    if (!agentId) return;
    try {
      await api.post(paths.agents.screenTriggerStop(agentId), {});
      setTriggerOn(false);
      toast.success(t("agents.screen_trigger_stopped"));
    } catch (error) {
      toastError(error, "agents.trigger_failed");
    }
  }, [agentId, t, toastError]);

  const downloadScreenshot = useCallback((image?: string, filename?: string) => {
    const target = image || screenshot;
    if (!target) return;
    void fetch(target, { credentials: "include" })
      .then((res) => {
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        return res.blob();
      })
      .then((blob) => downloadBlob(blob, filename || `screenshot_${agentId}_${Date.now()}.png`))
      .catch(() => { /* download failure is surfaced by the native dialog */ });
  }, [screenshot, agentId]);

  // Lightbox owns an independent copy of the image URL: gallery eviction
  // revokes the thumbnail URL, which must not blank an open fullscreen view.
  const modalOwnedRef = useRef<string | null>(null);
  const modalOpenRef = useRef(false);
  const openModal = useCallback((image: string) => {
    if (!image) return;
    if (modalOwnedRef.current) {
      revokeBlobUrl(modalOwnedRef.current);
      modalOwnedRef.current = null;
    }
    modalOpenRef.current = true;
    if (image.startsWith("blob:")) {
      // Clone via fetch so later eviction can't blank us; show the shared
      // URL instantly and swap in the owned copy when ready.
      setModalImage(image);
      fetch(image)
        .then((r) => r.blob())
        .then((b) => {
          if (!modalOpenRef.current) return;
          const url = URL.createObjectURL(b);
          if (modalOwnedRef.current) revokeBlobUrl(modalOwnedRef.current);
          modalOwnedRef.current = url;
          setModalImage(url);
        })
        .catch(() => {});
    } else {
      setModalImage(image);
    }
    setShowModal(true);
  }, []);

  const closeModal = useCallback(() => {
    modalOpenRef.current = false;
    setShowModal(false);
    if (modalOwnedRef.current) {
      revokeBlobUrl(modalOwnedRef.current);
      modalOwnedRef.current = null;
    }
  }, []);

  const activatePreview = useCallback((event: React.KeyboardEvent<HTMLElement>, image: string) => {
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      openModal(image);
    }
  }, [openModal]);

  useVisibleInterval(() => {
    const staleAfter = Math.max(5_000, optsRef.current.interval * 2_500);
    if (Date.now() - lastWsFrameAtRef.current < staleAfter) return;
    setWsLive(false);
    void captureScreenshot(false);
  }, monitoring && opts.autoRefresh ? Math.max(3_000, opts.interval * 1_000) : 0);

  useEffect(() => {
    lastCaptureIdRef.current = null;
    void captureScreenshot(false);
  }, [captureScreenshot]);

  useEffect(() => {
    if (prevIdRef.current === agentId) return;
    actionAbortRef.current?.abort();
    compositor.reset();
    const previousId = prevIdRef.current;
    if (monitoringRef.current && previousId) {
      monitoringRef.current = false;
      void api.post(paths.agents.screenStop(previousId), {}).catch(() => {});
    }
    setMonitoring(false);
    setMonitoringStatus("waiting");
    setWsLive(false);
    setTriggerOn(false);
    setScreenshot((prev) => { if (prev) revokeBlobUrl(prev); return null; });
    setScreenshotGallery((prev) => { prev.forEach((item) => revokeBlobUrl(item.data)); return []; });
    setResolution(null);
    lastFrameRef.current = null;
    lastCaptureIdRef.current = null;
    prevIdRef.current = agentId;
  }, [agentId, compositor]);

  useEffect(() => {
    if (!agentId) return;
    return subscribe((message) => {
      if (String(message.agent_id || "") !== agentId) return;
      if (message.type === "screenshot" && monitoringRef.current && message.data) {
        const fullData = frameDataUrl(String(message.data), String(message.mime || "image/png"));
        // A patch carries the damage rectangle of the region it encodes; a
        // full frame carries none and resets the composited image.
        recordFrame(fullData, { windowName: "Desktop", rect: parseRect(message.rect as string | undefined) }, true);
        return;
      }
      if (message.type === "screen_stream_error" && monitoringRef.current) {
        monitoringRef.current = false;
        setMonitoring(false);
        setWsLive(false);
        setStatus("error");
        setMonitoringStatus("offline");
        toast.error(String(message.error || t("agents.screen_start_failed")));
      }
    });
  }, [agentId, recordFrame, subscribe, t]);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      actionAbortRef.current?.abort();
      compositor.reset();
      if (frameRafRef.current !== null) cancelAnimationFrame(frameRafRef.current);
      // Frames queued for a flush that will never happen must not be applied
      // after unmount.
      pendingFrameRef.current = [];
      if (monitoringRef.current && prevIdRef.current) {
        monitoringRef.current = false;
        void api.post(paths.agents.screenStop(prevIdRef.current), {}).catch(() => {});
      }
      setScreenshot((prev) => { if (prev) revokeBlobUrl(prev); return prev; });
      setScreenshotGallery((prev) => { prev.forEach((item) => revokeBlobUrl(item.data)); return prev; });
      if (modalOwnedRef.current) {
        revokeBlobUrl(modalOwnedRef.current);
        modalOwnedRef.current = null;
      }
    };
    // Mount/unmount only: compositor.reset is stable (useCallback with stable
    // deps) and re-running this effect on every frame would abort live work.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  return {
    monitoring, monitoringStatus, status, busyAction,
    screenshot, screenshotGallery, lastUpdate, resolution, wsLive,
    triggerOn, showModal, modalImage,
    captureScreenshot, requestFreshCapture,
    startMonitoring, stopMonitoring,
    startTitleTrigger, stopTitleTrigger,
    downloadScreenshot, openModal, closeModal, activatePreview,
  };
}
