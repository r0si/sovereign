import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { toast } from "sonner";
import { useWS } from "@/lib/wsContext";
import { api } from "@/lib/api";
import { paths } from "@/lib/api-paths";
import { useVisibleInterval } from "@/lib/hooks/useVisibleInterval";
import { useErrorToast } from "@/lib/hooks/useErrorToast";
import { useI18n } from "@/lib/i18n";
import { logger } from "@/lib/logger";
import { nowTime } from "@/lib/utils";
import { implantBlocksDest } from "@/lib/implant-version";
import { sourceAllowsInput, useWebRTCLive } from "./useWebRTCLive";
import {
  MAX_WHEEL_NOTCHES,
  clickCount,
  keyFromEvent,
  modsFromEvent,
  modifierFromEvent,
  mouseButtonFromEvent,
  wheelNotches,
  type RemoteKeyEvent,
  type RemoteMouseButton,
  type RemotePointerEvent,
} from "./input-events";

type TKey = (key: string, params?: Record<string, string | number>) => string;

export type RdpStatus = "waiting" | "capturing" | "connected" | "reconnecting" | "error";

export interface ResolutionOption {
  value: string;
  label: string;
  interval: number;
}

const INTERVAL_BY_RES: Record<string, number> = {
  low: 2000,
  medium: 1000,
  high: 500,
  ultra: 250,
};

/**
 * Maps a client point inside a media element that KEEPS the source aspect
 * ratio back to source pixels. Letterbox clicks clamp to the nearest edge
 * instead of producing coordinates outside the remote screen, and the same
 * math serves the <video> (H.264) and the region-mode <canvas>.
 */
export function mapContainedPoint(
  clientX: number,
  clientY: number,
  rect: { left: number; top: number; width: number; height: number },
  sourceW: number,
  sourceH: number,
): { x: number; y: number } {
  if (sourceW <= 0 || sourceH <= 0) return { x: 0, y: 0 };
  const scale = Math.min(rect.width / sourceW, rect.height / sourceH) || 1;
  const renderW = sourceW * scale;
  const renderH = sourceH * scale;
  const offsetX = (rect.width - renderW) / 2;
  const offsetY = (rect.height - renderH) / 2;
  const x = Math.round((clientX - rect.left - offsetX) / scale);
  const y = Math.round((clientY - rect.top - offsetY) / scale);
  return {
    x: Math.min(Math.max(x, 0), sourceW - 1),
    y: Math.min(Math.max(y, 0), sourceH - 1),
  };
}

export function canAcceptRemoteInput(
  sessionActive: boolean,
  live: boolean,
  source: "screen" | "webcam",
  control: { holder: string; you: boolean } | null,
): boolean {
  return sessionActive && sourceAllowsInput(source) && (!live || !control || control.you);
}

/**
 * Remote-desktop session state: screenshot-stream capture, start/stop,
 * mouse/keyboard remote input, fullscreen, and version gating.
 * Experimental: screenshot stream + remote_input tasks, not a full RDP stack.
 */
export function useRemoteDesktop(agentId: string) {
  const { t } = useI18n();
  const { toastError } = useErrorToast();
  const { subscribe } = useWS();

  const RESOLUTIONS: ResolutionOption[] = useMemo(
    () => [
      { value: "low", label: t("agents.rdp_low"), interval: INTERVAL_BY_RES.low },
      { value: "medium", label: t("agents.rdp_medium"), interval: INTERVAL_BY_RES.medium },
      { value: "high", label: t("agents.rdp_high"), interval: INTERVAL_BY_RES.high },
      { value: "ultra", label: t("agents.rdp_ultra"), interval: INTERVAL_BY_RES.ultra },
    ],
    [t],
  );

  const id = agentId;
  const live = useWebRTCLive(id);
  const {
    active: liveActive,
    status: liveStatus,
    error: liveError,
    liveStats,
    qualityError,
    qualityNotice,
    displays: liveDisplays,
    selectedDisplay,
    selectDisplay,
    clipboard: liveClipboard,
    clipboardError: liveClipboardError,
    requestClipboard: liveRequestClipboard,
    pushClipboard: livePushClipboard,
    clipboardHistory: liveClipboardHistory,
    requestClipboardHistory: liveRequestClipboardHistory,
    loadHistoryItem: liveLoadHistoryItem,
    pasteLocalClipboard: livePasteLocalClipboard,
    copyClipboardToLocal: liveCopyClipboardToLocal,
    messageStatus: liveMessageStatus,
    sendMessage: liveSendMessage,
    keysOn: liveKeysOn,
    keysFeed: liveKeysFeed,
    toggleKeys: liveToggleKeys,
    keywordAlerts: liveKeywordAlerts,
    keywordWatchOn: liveKeywordWatchOn,
    configureKeywordWatch: liveConfigureKeywordWatch,
    control: liveControl,
    takeControl: liveTakeControl,
    releaseControl: liveReleaseControl,
    inputCapabilities: liveInputCapabilities,
    differential: liveDifferential,
    toggleDifferential: liveToggleDifferential,
    // The target's own pointer in the capture (distinct from hideCursor below,
    // which hides the pointer the console draws). Destructured under a live*
    // name because `hideCursor` is already a local callback further down.
    hideCursor: liveHideCursorTarget,
    toggleHideCursor: liveToggleHideCursorTarget,
    audioOn: liveAudioOn,
    audioMuted: liveAudioMuted,
    audioVolume: liveAudioVolume,
    audioError: liveAudioError,
    audioRef: liveAudioRef,
    toggleAudio: liveToggleAudio,
    audioMode: liveAudioMode,
    audioDevice: liveAudioDevice,
    audioSource: liveAudioSource,
    audioQuality: liveAudioQuality,
    selectAudioQuality: liveSelectAudioQuality,
    audioDevices: liveAudioDevices,
    requestAudioDevices: liveRequestAudioDevices,
    selectAudioSource: liveSelectAudioSource,
    videoSource: liveVideoSource,
    setVideoSource: liveSetVideoSource,
    webcamDevice: liveWebcamDevice,
    setWebcamDevice: liveSetWebcamDevice,
    videoDevices: liveVideoDevices,
    requestVideoDevices: liveRequestVideoDevices,
    requestDisplays: liveRequestDisplays,
    regionOn: liveRegionOn,
    regionError: liveRegionError,
    tileFrame: liveTileFrame,
    toggleRegion: liveToggleRegion,
    regionCanvasRef: liveRegionCanvasRef,
    setAudioMuted: liveSetAudioMuted,
    setAudioVolume: liveSetAudioVolume,
    presets: livePresets,
    livePreset,
    setLivePreset,
    liveWidth,
    liveHeight,
    videoRef: liveVideoRef,
    start: startLive,
    stop: stopLive,
    sendInput: sendLiveInput,
    markPlaying: markLivePlaying,
  } = live;
  const [mode, setModeState] = useState<"snapshot" | "live">("snapshot");
  const [monitoring, setMonitoring] = useState(false);
  const monitoringRef = useRef(false);
  // A monitor session is "started" the moment the start request is dispatched
  // (a client-side abort can still leave it running server-side) and only
  // ends when the stop request resolves. The server's screen-monitor slot is
  // per-AGENT with no client ownership, so every stop decision below keys
  // off this ref instead of firing unconditionally.
  const sessionStartedRef = useRef(false);
  const [status, setStatus] = useState<RdpStatus>("waiting");
  const [screenData, setScreenData] = useState<string | null>(null);
  const [resolution, setResolution] = useState<string>("medium");
  const [isFullscreen, setIsFullscreen] = useState(false);
  const [lastUpdate, setLastUpdate] = useState<string>("-");
  const [wsLive, setWsLive] = useState(false);
  const [mouseX, setMouseX] = useState(0);
  const [mouseY, setMouseY] = useState(0);
  const [showCursor, setShowCursor] = useState(false);
  const [nativeWidth, setNativeWidth] = useState(0);
  const [nativeHeight, setNativeHeight] = useState(0);
  const [agentVersion, setAgentVersion] = useState("");

  const imgRef = useRef<HTMLImageElement>(null);
  const containerRef = useRef<HTMLDivElement>(null);
  const moveThrottleRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const lastFrameRef = useRef<string | null>(null);
  // Timestamp of the last frame received over the dashboard WS push. While it
  // is fresh the HTTP fallback poll is skipped (the WS is the primary path).
  const wsLastFrameRef = useRef(0);
  const frameRafRef = useRef<number | null>(null);
  const pendingFrameRef = useRef<{ data: string; width?: number; height?: number } | null>(null);
  const cursorRafRef = useRef<number | null>(null);
  const pendingCursorRef = useRef<{ x: number; y: number } | null>(null);
  const captureBusyRef = useRef(false);
  const actionAbortRef = useRef<AbortController | null>(null);
  // Reset monitoring state when agent id changes (Next.js reuses
  // the component instance when only the [id] param changes).
  const prevIdRef = useRef(id);
  useEffect(() => {
    if (prevIdRef.current !== id) {
      // Stop any monitor for the previous agent. sessionStartedRef covers
      // both "started" and "start in flight" (monitoringRef is only set
      // after the start POST resolves).
      if (sessionStartedRef.current) {
        actionAbortRef.current?.abort();
        monitoringRef.current = false;
        sessionStartedRef.current = false;
        setMonitoring(false);
        setStatus("waiting");
        setWsLive(false);
        api.post(paths.agents.screenStop(prevIdRef.current)).catch(() => {});
      }
      setScreenData(null);
      lastFrameRef.current = null;
      wsLastFrameRef.current = 0;
      prevIdRef.current = id;
    }
  }, [id]);

  const pollInterval = INTERVAL_BY_RES[resolution] ?? 1000;
  const versionBlocked = implantBlocksDest(agentVersion, "experimental");
  const sessionActive = monitoring || liveActive;
  // A camera view has no desktop to click or type into.
  const inputEnabled = liveActive
    ? liveStatus === "connected" && canAcceptRemoteInput(sessionActive, true, liveVideoSource, liveControl)
    : canAcceptRemoteInput(sessionActive, false, liveVideoSource, liveControl);
  const displayStatus: RdpStatus = liveActive
    ? liveStatus === "connected"
      ? "connected"
      : liveStatus === "reconnecting"
        ? "reconnecting"
        : liveStatus === "error"
          ? "error"
          : "capturing"
    : mode === "live"
      ? liveStatus === "error"
        ? "error"
        : liveStatus === "connecting"
          ? "capturing"
          : "waiting"
      : status;

  useEffect(() => {
    if (liveStatus === "connected") setLastUpdate(nowTime());
  }, [liveStatus]);

  useEffect(() => {
    if (!id) return;
    const ac = new AbortController();
    api.get(paths.agents.one(id), { signal: ac.signal })
      .then((data) => {
        const raw = (data.agent || data) as { version?: string };
        setAgentVersion(String(raw.version || ""));
      })
      .catch(() => setAgentVersion(""));
    return () => ac.abort();
  }, [id]);

  // Skip polls while the tab is hidden and never start a capture while the
  // previous one is still in flight — keeps slow links from stacking requests.
  const shouldCapture = useCallback(() => !document.hidden && !captureBusyRef.current, []);

  const commitFrame = useCallback((fullData: string, width = 0, height = 0) => {
    pendingFrameRef.current = { data: fullData, width, height };
    if (frameRafRef.current !== null) return;
    frameRafRef.current = requestAnimationFrame(() => {
      frameRafRef.current = null;
      const p = pendingFrameRef.current;
      pendingFrameRef.current = null;
      if (!p) return;
      if (p.data === lastFrameRef.current) return;
      lastFrameRef.current = p.data;
      setLastUpdate(nowTime());
      setStatus("connected");
      setScreenData(p.data);
      if (p.width) setNativeWidth(p.width);
      if (p.height) setNativeHeight(p.height);
    });
  }, []);

  // Background poll failures only update status, never toast.error on every
  // tick (which creates a toast storm for offline beacons). Only
  // user-initiated actions (startMonitoring) toast.
  const captureFrame = useCallback(async (signal?: AbortSignal, force = false) => {
    if (!id) return;
    if (captureBusyRef.current || signal?.aborted) return;
    // WS frames are the primary transport; skip the HTTP fallback while they
    // keep arriving (grace = max(5s, 2.5 poll periods)). `force` is used for
    // the first capture after start, when no WS frame can have arrived yet.
    if (!force && wsLastFrameRef.current > 0 &&
        Date.now() - wsLastFrameRef.current < Math.max(5000, pollInterval * 2.5)) {
      return;
    }
    captureBusyRef.current = true;
    try {
      const data = await api.get(paths.agents.screenshot(id), { signal });
      const imgData = (data.image || data.data || data.screenshot || "") as string;
      if (imgData) {
        const fullData = imgData.startsWith("data:") ? imgData : `data:image/png;base64,${imgData}`;
        commitFrame(fullData, data.width as number, data.height as number);
      }
    } catch {
      if (signal?.aborted) return;
      setStatus("error");
      // No toast — let the status indicator communicate the error.
    } finally {
      captureBusyRef.current = false;
    }
  }, [id, commitFrame, pollInterval]);

  const startMonitoring = useCallback(async () => {
    if (!id) return;
    if (monitoringRef.current || actionAbortRef.current) return;
    if (versionBlocked) {
      toast.error(t("agents.version_unknown_dest"));
      return;
    }
    const actionAbort = new AbortController();
    actionAbortRef.current = actionAbort;
    sessionStartedRef.current = true; // set at dispatch: a client-side abort may leave the monitor running server-side
    setStatus("capturing");
    try {
      // The server rejects intervals outside 1..60 seconds; ui intervals are
      // in ms (250..2000), so convert and clamp before posting. Sending the
      // raw ms value made every fresh RD start 400 ("interval must be between
      // 1 and 60 seconds") — the page only ever worked when a monitor was
      // already active from the Screen tab.
      const streamIntervalSec = Math.max(1, Math.round(pollInterval / 1000));
      await api.post(paths.agents.screenStart(id), { interval: String(streamIntervalSec) }, { signal: actionAbort.signal });
      if (actionAbort.signal.aborted) return;
      setMonitoring(true);
      monitoringRef.current = true;
      await captureFrame(actionAbort.signal, true);
    } catch (e) {
      if (actionAbort.signal.aborted) return;
      sessionStartedRef.current = false; // the server rejected the start: no session to stop
      setStatus("error");
      setMonitoring(false);
      monitoringRef.current = false;
      toastError(e, "agents.rdp_start_failed");
    } finally {
      if (actionAbortRef.current === actionAbort) actionAbortRef.current = null;
    }
  }, [id, versionBlocked, t, pollInterval, captureFrame, toastError]);

  const stopMonitoring = useCallback(async () => {
    if (!id) return;
    actionAbortRef.current?.abort();
    const actionAbort = new AbortController();
    actionAbortRef.current = actionAbort;
    setMonitoring(false);
    monitoringRef.current = false;
    setStatus("waiting");
    wsLastFrameRef.current = 0;
    try {
      await api.post(paths.agents.screenStop(id), undefined, { signal: actionAbort.signal });
      sessionStartedRef.current = false; // stop took effect
    } catch (e) {
      if (actionAbort.signal.aborted) return; // the unmount cleanup re-issues the stop
      toastError(e, "agents.rdp_stop_failed");
    } finally {
      if (actionAbortRef.current === actionAbort) actionAbortRef.current = null;
    }
  }, [id, toastError]);

  useVisibleInterval(
    () => { if (shouldCapture()) void captureFrame(); },
    monitoring ? pollInterval : 0,
  );

  useEffect(() => {
    if (!id) return;
    return subscribe((msg) => {
      if (!monitoringRef.current) return;
      if (msg.type === "screenshot" && String(msg.agent_id) === id && msg.data) {
        wsLastFrameRef.current = Date.now();
        setWsLive(true);
        const fullData = String(msg.data).startsWith("data:")
          ? String(msg.data)
          : `data:image/jpeg;base64,${String(msg.data)}`;
        commitFrame(fullData, msg.width ? Number(msg.width) : 0, msg.height ? Number(msg.height) : 0);
      }
    });
  }, [subscribe, id, commitFrame]);

  useEffect(() => {
    return () => {
      actionAbortRef.current?.abort();
      if (moveThrottleRef.current) clearTimeout(moveThrottleRef.current);
      if (frameRafRef.current !== null) cancelAnimationFrame(frameRafRef.current);
      if (cursorRafRef.current !== null) cancelAnimationFrame(cursorRafRef.current);
      if (!id) return;
      // The server's screen-monitor slot is per-AGENT with no client
      // ownership: an unconditional stop here would kill a monitor started
      // from another tab/page (e.g. the Screen tab's useScreenMonitor),
      // which would then freeze silently. Only stop a session this hook
      // dispatched (sessionStartedRef), and an aborted in-flight stop stays
      // "started" so the stop is re-issued here instead of lost.
      if (!sessionStartedRef.current) return;
      api.post(paths.agents.screenStop(id)).catch((e) => { logger.error("screenStop failed", e); });
    };
  }, [id]);

  const coordsFromClient = useCallback((clientX: number, clientY: number) => {
    if (liveActive) {
      if (liveRegionOn) {
        const canvas = liveRegionCanvasRef.current;
        if (!canvas) return { x: 0, y: 0 };
        const sourceW = canvas.width || liveTileFrame?.width || liveWidth || 1280;
        const sourceH = canvas.height || liveTileFrame?.height || liveHeight || 720;
        return mapContainedPoint(clientX, clientY, canvas.getBoundingClientRect(), sourceW, sourceH);
      }
      const video = liveVideoRef.current;
      if (!video) return { x: 0, y: 0 };
      const sourceW = video.videoWidth || liveWidth || 1280;
      const sourceH = video.videoHeight || liveHeight || 720;
      // The <video> keeps the source aspect ratio inside a larger stage, so
      // map through the contained rectangle and clamp clicks on the black
      // bars instead of sending coordinates outside the remote screen.
      return mapContainedPoint(clientX, clientY, video.getBoundingClientRect(), sourceW, sourceH);
    }
    const img = imgRef.current;
    if (!img) return { x: 0, y: 0 };
    const rect = img.getBoundingClientRect();
    const scaleX = (img.naturalWidth || nativeWidth || 1920) / rect.width;
    const scaleY = (img.naturalHeight || nativeHeight || 1080) / rect.height;
    const x = Math.round((clientX - rect.left) * scaleX);
    const y = Math.round((clientY - rect.top) * scaleY);
    return { x, y };
  }, [liveActive, liveRegionOn, liveRegionCanvasRef, liveTileFrame, liveVideoRef, liveWidth, liveHeight, nativeWidth, nativeHeight]);

  const getRelativeCoords = useCallback((e: React.MouseEvent<HTMLDivElement | HTMLImageElement>) => {
    // Read synchronously: the throttled move sender below must not touch a
    // (possibly pooled/recycled) SyntheticEvent after the handler returns.
    return coordsFromClient(e.clientX, e.clientY);
  }, [coordsFromClient]);

  // Backpressure for move frames: at most one in flight, so slow links don't
  // stack unbounded POSTs behind the 50ms throttle.
  const moveInflightRef = useRef(false);
  const activePointerRef = useRef<{
    pointerId: number;
    button: RemoteMouseButton;
    startX: number;
    startY: number;
    lastX: number;
    lastY: number;
    dragged: boolean;
  } | null>(null);
  const heldKeysRef = useRef<Set<string>>(new Set());

  const releaseHeldInput = useCallback(() => {
    if (liveActive && (heldKeysRef.current.size > 0 || activePointerRef.current)) {
      sendLiveInput({ type: "input_release" });
    }
    heldKeysRef.current.clear();
    activePointerRef.current = null;
  }, [liveActive, sendLiveInput]);

  const previousControlYouRef = useRef(false);
  useEffect(() => {
    const you = liveControl?.you === true;
    if (previousControlYouRef.current && !you) releaseHeldInput();
    previousControlYouRef.current = you;
  }, [liveControl, releaseHeldInput]);
  useEffect(() => () => releaseHeldInput(), [releaseHeldInput]);
  useEffect(() => {
    if (liveActive && liveStatus !== "connected") releaseHeldInput();
  }, [liveActive, liveStatus, releaseHeldInput]);

  const handleClick = useCallback(async (e: React.MouseEvent<HTMLDivElement>) => {
    if (liveActive && liveInputCapabilities.heldInput) return;
    if (!inputEnabled || !id) return;
    const { x, y } = getRelativeCoords(e);
    const mods = modsFromEvent(e);
    const count = clickCount(e.detail);
    if (liveActive) {
      sendLiveInput({ type: "click", x, y, count, ...(mods.length ? { mods } : {}) });
      return;
    }
    try {
      await api.postJson(paths.agents.remoteInput(id), { type: "click", x, y, count, ...(mods.length ? { mods } : {}) });
    } catch (err) {
      toastError(err, "agents.rdp_capture_failed");
    }
  }, [inputEnabled, liveActive, liveInputCapabilities.heldInput, sendLiveInput, id, getRelativeCoords, toastError]);

  // Right click and middle click are separate wire types: an agent build that
  // predates them refuses the event instead of silently left-clicking.
  const sendPointerAction = useCallback((event: RemotePointerEvent) => {
    if (!inputEnabled || !id) return;
    if (liveActive) {
      sendLiveInput(event);
      return;
    }
    api.postJson(paths.agents.remoteInput(id), event).catch(() => {});
  }, [inputEnabled, liveActive, sendLiveInput, id]);

  const handlePointerDown = useCallback((e: React.PointerEvent<HTMLDivElement>) => {
    if (!liveActive || !liveInputCapabilities.heldInput || !liveInputCapabilities.pointer || !inputEnabled || !id) return;
    const button = mouseButtonFromEvent(e.button);
    if (!button) return;
    e.preventDefault();
    e.currentTarget.focus();
    e.currentTarget.setPointerCapture(e.pointerId);
    const { x, y } = coordsFromClient(e.clientX, e.clientY);
    activePointerRef.current = {
      pointerId: e.pointerId, button, startX: e.clientX, startY: e.clientY,
      lastX: e.clientX, lastY: e.clientY, dragged: false,
    };
    sendLiveInput({ type: "mouse_down", x, y, button });
  }, [liveActive, liveInputCapabilities, inputEnabled, id, coordsFromClient, sendLiveInput]);

  const releasePointer = useCallback((pointerId: number, x: number, y: number) => {
    const active = activePointerRef.current;
    if (!active || active.pointerId !== pointerId) return;
    if (liveActive && liveInputCapabilities.heldInput) {
      const point = coordsFromClient(x, y);
      sendLiveInput({ type: "mouse_up", ...point, button: active.button });
    }
    activePointerRef.current = null;
  }, [liveActive, liveInputCapabilities.heldInput, coordsFromClient, sendLiveInput]);

  const handlePointerUp = useCallback((e: React.PointerEvent<HTMLDivElement>) => {
    releasePointer(e.pointerId, e.clientX, e.clientY);
    if (e.currentTarget.hasPointerCapture(e.pointerId)) e.currentTarget.releasePointerCapture(e.pointerId);
  }, [releasePointer]);

  const handlePointerCancel = useCallback((e: React.PointerEvent<HTMLDivElement>) => {
    const active = activePointerRef.current;
    if (active?.pointerId === e.pointerId) releasePointer(e.pointerId, active.lastX, active.lastY);
    if (e.currentTarget.hasPointerCapture(e.pointerId)) e.currentTarget.releasePointerCapture(e.pointerId);
  }, [releasePointer]);

  const handleLostPointerCapture = useCallback((e: React.PointerEvent<HTMLDivElement>) => {
    const active = activePointerRef.current;
    if (active?.pointerId === e.pointerId) releasePointer(e.pointerId, active.lastX, active.lastY);
  }, [releasePointer]);

  const handleContextMenu = useCallback((e: React.MouseEvent<HTMLDivElement>) => {
    if (liveActive) e.preventDefault();
    if (!inputEnabled || (liveActive && liveInputCapabilities.heldInput)) return;
    const { x, y } = getRelativeCoords(e);
    const mods = modsFromEvent(e);
    sendPointerAction({ type: "click_right", x, y, count: 1, ...(mods.length ? { mods } : {}) });
  }, [inputEnabled, liveActive, liveInputCapabilities.heldInput, getRelativeCoords, sendPointerAction]);

  const handleMouseDown = useCallback((e: React.MouseEvent<HTMLDivElement>) => {
    if (e.button !== 1) return;
    if (liveActive) e.preventDefault();
    if (!inputEnabled || (liveActive && liveInputCapabilities.heldInput)) return;
    const { x, y } = getRelativeCoords(e);
    const mods = modsFromEvent(e);
    sendPointerAction({ type: "click_middle", x, y, count: 1, ...(mods.length ? { mods } : {}) });
  }, [inputEnabled, liveActive, liveInputCapabilities.heldInput, getRelativeCoords, sendPointerAction]);

  // Wheel events arrive in bursts; accumulate them and send at most one event
  // per animation frame so a fast scroll becomes a few notches, not thirty.
  const wheelAccumRef = useRef(0);
  const wheelRafRef = useRef<number | null>(null);
  const wheelPosRef = useRef({ x: 0, y: 0 });

  const handleWheel = useCallback((e: React.WheelEvent<HTMLDivElement>) => {
    if (!inputEnabled) return;
    e.preventDefault();
    const { x, y } = coordsFromClient(e.clientX, e.clientY);
    wheelPosRef.current = { x, y };
    wheelAccumRef.current += wheelNotches(e.deltaY, e.deltaMode);
    if (wheelRafRef.current !== null) return;
    wheelRafRef.current = requestAnimationFrame(() => {
      wheelRafRef.current = null;
      const delta = wheelAccumRef.current;
      wheelAccumRef.current = 0;
      if (delta === 0) return;
      let remaining = delta;
      while (remaining !== 0) {
        const step = Math.max(-MAX_WHEEL_NOTCHES, Math.min(MAX_WHEEL_NOTCHES, remaining));
        remaining -= step;
        sendPointerAction({ type: "wheel", ...wheelPosRef.current, delta: step });
      }
    });
  }, [inputEnabled, coordsFromClient, sendPointerAction]);

  useEffect(() => () => {
    if (moveThrottleRef.current !== null) clearTimeout(moveThrottleRef.current);
    if (wheelRafRef.current !== null) cancelAnimationFrame(wheelRafRef.current);
  }, []);

  const handlePointerMove = useCallback((e: React.PointerEvent<HTMLDivElement>) => {
    if (!id) return;
    const active = activePointerRef.current;
    if (active?.pointerId === e.pointerId) {
      active.lastX = e.clientX;
      active.lastY = e.clientY;
      if (Math.hypot(e.clientX - active.startX, e.clientY - active.startY) > 3) active.dragged = true;
    }
    const rect = containerRef.current?.getBoundingClientRect();
    if (rect) {
      pendingCursorRef.current = { x: e.clientX - rect.left, y: e.clientY - rect.top };
      if (cursorRafRef.current === null) {
        cursorRafRef.current = requestAnimationFrame(() => {
          cursorRafRef.current = null;
          const p = pendingCursorRef.current;
          pendingCursorRef.current = null;
          if (!p) return;
          setMouseX(p.x);
          setMouseY(p.y);
          setShowCursor(true);
        });
      }
    }
    if (!inputEnabled || moveThrottleRef.current) return;
    const { x, y } = coordsFromClient(e.clientX, e.clientY);
    moveThrottleRef.current = setTimeout(() => {
      moveThrottleRef.current = null;
      if (liveActive) {
        sendLiveInput({ type: "move", x, y });
        return;
      }
      if (moveInflightRef.current) return;
      moveInflightRef.current = true;
      api.postJson(paths.agents.remoteInput(id), { type: "move", x, y })
        .catch(() => {})
        .finally(() => { moveInflightRef.current = false; });
    }, 50);
  }, [inputEnabled, liveActive, sendLiveInput, id, coordsFromClient]);

  const handleMouseMove = useCallback(
    (e: React.MouseEvent<HTMLDivElement>) => handlePointerMove(e as unknown as React.PointerEvent<HTMLDivElement>),
    [handlePointerMove],
  );

  const hideCursor = useCallback(() => setShowCursor(false), []);

  useEffect(() => {
    if (!id) return;
    const inDesktop = (target: EventTarget | null) =>
      target instanceof Node && containerRef.current?.contains(target) === true;
    const editable = (target: EventTarget | null) =>
      target instanceof HTMLInputElement ||
      target instanceof HTMLTextAreaElement ||
      target instanceof HTMLSelectElement ||
      (target instanceof HTMLElement && target.isContentEditable);
    const send = (event: RemoteKeyEvent) => {
      if (liveActive) return sendLiveInput(event);
      api.postJson(paths.agents.remoteInput(id), event).catch(() => {});
      return true;
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (!inDesktop(e.target) || editable(e.target)) return;
      if (liveActive && liveInputCapabilities.heldInput) {
        if (!inputEnabled || e.repeat) return;
        const key = modifierFromEvent(e) ?? keyFromEvent(e);
        if (!key) return;
        if (e.key !== "Escape") e.preventDefault();
        if (send({ type: "key_down", key })) heldKeysRef.current.add(key);
        return;
      }
      if (!inputEnabled) return;
      const key = keyFromEvent(e);
      if (!key) return;
      if (e.key !== "Escape") e.preventDefault();
      send({ type: "key", key, ...(modsFromEvent(e).length ? { mods: modsFromEvent(e) } : {}) });
    };
    const onKeyUp = (e: KeyboardEvent) => {
      if (!inDesktop(e.target) || editable(e.target) || !liveActive || !liveInputCapabilities.heldInput) return;
      const key = modifierFromEvent(e) ?? keyFromEvent(e);
      if (!key) return;
      if (e.key !== "Escape") e.preventDefault();
      send({ type: "key_up", key });
      heldKeysRef.current.delete(key);
    };
    const onVisibility = () => {
      if (document.visibilityState === "hidden") releaseHeldInput();
    };
    document.addEventListener("keydown", onKeyDown);
    document.addEventListener("keyup", onKeyUp);
    window.addEventListener("blur", releaseHeldInput);
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      document.removeEventListener("keydown", onKeyDown);
      document.removeEventListener("keyup", onKeyUp);
      window.removeEventListener("blur", releaseHeldInput);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [inputEnabled, liveActive, liveInputCapabilities.heldInput, sendLiveInput, id, releaseHeldInput]);


  const toggleFullscreen = useCallback(async () => {
    if (!containerRef.current) return;
    if (!document.fullscreenElement) {
      await containerRef.current.requestFullscreen();
    } else {
      await document.exitFullscreen();
    }
  }, []);

  useEffect(() => {
    const handler = () => setIsFullscreen(!!document.fullscreenElement);
    document.addEventListener("fullscreenchange", handler);
    return () => document.removeEventListener("fullscreenchange", handler);
  }, []);

  useEffect(() => {
    if (!sessionActive) return;
    const handler = (e: KeyboardEvent) => {
      if (!e.ctrlKey || !e.shiftKey || e.key.toLowerCase() !== "f") return;
      const target = e.target;
      if (target instanceof HTMLInputElement || target instanceof HTMLTextAreaElement ||
          target instanceof HTMLSelectElement || (target instanceof HTMLElement && target.isContentEditable)) return;
      e.preventDefault();
      void toggleFullscreen().catch(() => {});
    };
    document.addEventListener("keydown", handler);
    return () => document.removeEventListener("keydown", handler);
  }, [sessionActive, toggleFullscreen]);

  const setMode = useCallback((next: "snapshot" | "live") => {
    if (monitoringRef.current || liveActive) return;
    setModeState(next);
    if (next === "snapshot") setStatus("waiting");
  }, [liveActive]);

  const startLiveMode = useCallback(async () => {
    if (!id) return;
    if (versionBlocked) {
      toast.error(t("agents.version_unknown_dest"));
      return;
    }
    try {
      await startLive(livePreset, selectedDisplay, liveDifferential, liveAudioOn, liveRegionOn, liveVideoSource);
    } catch (e) {
      toastError(e, "agents.rdp_live_start_failed");
    }
  }, [id, versionBlocked, startLive, livePreset, selectedDisplay, liveDifferential, liveAudioOn, liveRegionOn, liveVideoSource, t, toastError]);

  const handleStart = useCallback(() => {
    if (mode === "live") {
      void startLiveMode();
      return;
    }
    void startMonitoring();
  }, [mode, startLiveMode, startMonitoring]);

  const handleStop = useCallback(() => {
    if (liveActive) {
      void stopLive();
      return;
    }
    void stopMonitoring();
  }, [liveActive, stopLive, stopMonitoring]);

  return {
    t: t as TKey,
    RESOLUTIONS, pollInterval,
    monitoring, sessionActive, inputEnabled, status: displayStatus, rawStatus: status, screenData, resolution, setResolution,
    isFullscreen, lastUpdate, wsLive,
    mouseX, mouseY, showCursor, nativeWidth, nativeHeight,
    versionBlocked,
    imgRef, containerRef,
    startMonitoring, stopMonitoring, handleStart, handleStop,
    handleClick, handleMouseMove, handlePointerDown, handlePointerMove, handlePointerUp, handlePointerCancel, handleLostPointerCapture,
    handleContextMenu, handleMouseDown, handleWheel, hideCursor,
    // The target's own pointer in the capture (distinct from hideCursor above,
    // which hides the pointer the console draws).
    hideTargetCursor: liveHideCursorTarget,
    toggleHideTargetCursor: liveToggleHideCursorTarget,
    toggleFullscreen,
    setNativeWidth, setNativeHeight,
    mode, setMode,
    liveActive, liveStatus, liveError, liveStats, qualityError, qualityNotice, livePresets, livePreset, setLivePreset,
    liveWidth, liveHeight, liveVideoRef, markLivePlaying, liveInputError: live.inputError,
    displays: liveDisplays, selectedDisplay, selectDisplay,
    clipboard: liveClipboard, clipboardError: liveClipboardError,
    requestClipboard: liveRequestClipboard, pushClipboard: livePushClipboard,
    clipboardHistory: liveClipboardHistory, requestClipboardHistory: liveRequestClipboardHistory,
    loadHistoryItem: liveLoadHistoryItem,
    pasteLocalClipboard: livePasteLocalClipboard, copyClipboardToLocal: liveCopyClipboardToLocal,
    messageStatus: liveMessageStatus, sendMessage: liveSendMessage,
    keysOn: liveKeysOn, keysFeed: liveKeysFeed, toggleKeys: liveToggleKeys,
    keywordAlerts: liveKeywordAlerts, keywordWatchOn: liveKeywordWatchOn,
    configureKeywordWatch: liveConfigureKeywordWatch,
    control: liveControl, takeControl: liveTakeControl, releaseControl: liveReleaseControl,
    inputCapabilities: liveInputCapabilities,
    differential: liveDifferential, toggleDifferential: liveToggleDifferential,
    audioOn: liveAudioOn, audioMuted: liveAudioMuted, audioVolume: liveAudioVolume,
    audioError: liveAudioError, audioRef: liveAudioRef, toggleAudio: liveToggleAudio,
    audioMode: liveAudioMode, audioDevice: liveAudioDevice, audioSource: liveAudioSource, audioQuality: liveAudioQuality, selectAudioQuality: liveSelectAudioQuality, audioDevices: liveAudioDevices, requestAudioDevices: liveRequestAudioDevices, selectAudioSource: liveSelectAudioSource,
    videoSource: liveVideoSource,
    setVideoSource: liveSetVideoSource,
    webcamDevice: liveWebcamDevice,
    setWebcamDevice: liveSetWebcamDevice,
    videoDevices: liveVideoDevices,
    requestVideoDevices: liveRequestVideoDevices,
    requestDisplays: liveRequestDisplays,
    regionOn: liveRegionOn, regionError: liveRegionError, tileFrame: liveTileFrame, toggleRegion: liveToggleRegion,
    regionCanvasRef: liveRegionCanvasRef,
    setAudioMuted: liveSetAudioMuted, setAudioVolume: liveSetAudioVolume,
  };
}
