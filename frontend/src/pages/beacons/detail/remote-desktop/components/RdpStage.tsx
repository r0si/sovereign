import { memo, type RefObject, useState } from "react";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { EmptyState } from "@/components/ui/empty-state";
import { SafeImg } from "@/components/ui/safe-img";
import { Spinner } from "@/components/ui/spinner";
import { StageStatus } from "@/components/ui/stage-status";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { Clock, Compass, Keyboard, Minus, Mouse, Plus, Square, TriangleAlert, Users, Zap } from "lucide-react";
import { safeImageSrc } from "@/lib/safeUrl";
import type { RdpStatus } from "./useRemoteDesktop";
import RegionCanvas from "./RegionCanvas";
import RdpStats from "./RdpStats";
import type { TileFrame } from "./useWebRTCLive";
import type { LiveStats } from "./live-quality";

type TKey = (key: string, params?: Record<string, string | number>) => string;

interface RdpStageProps {
  t: TKey;
  status: RdpStatus;
  inputEnabled: boolean;
  live: boolean;
  liveMode: boolean;
  lastUpdate: string;
  wsLive: boolean;
  screenData: string | null;
  liveError: string;
  liveInputError?: string;
  qualityError?: string;
  qualityNotice?: string;
  stats: LiveStats | null;
  pointerUnavailable: boolean;
  isFullscreen: boolean;
  onExitFullscreen: () => void;
  onStop: () => void;
  nativeWidth: number;
  nativeHeight: number;
  mouseX: number;
  mouseY: number;
  showCursor: boolean;
  containerRef: RefObject<HTMLDivElement | null>;
  imgRef: RefObject<HTMLImageElement | null>;
  videoRef: RefObject<HTMLVideoElement | null>;
  regionCanvasRef: RefObject<HTMLCanvasElement | null>;
  regionOn: boolean;
  regionError: string;
  cameraView: boolean;
  tileFrame: TileFrame | null;
  onImageLoad: (w: number, h: number) => void;
  onVideoPlaying: () => void;
  onClick: (e: React.MouseEvent<HTMLDivElement>) => void;
  onContextMenu: (e: React.MouseEvent<HTMLDivElement>) => void;
  onMouseDown: (e: React.MouseEvent<HTMLDivElement>) => void;
  onPointerDown: (e: React.PointerEvent<HTMLDivElement>) => void;
  onPointerMove: (e: React.PointerEvent<HTMLDivElement>) => void;
  onPointerUp: (e: React.PointerEvent<HTMLDivElement>) => void;
  onPointerCancel: (e: React.PointerEvent<HTMLDivElement>) => void;
  onLostPointerCapture: (e: React.PointerEvent<HTMLDivElement>) => void;
  onWheel: (e: React.WheelEvent<HTMLDivElement>) => void;
  onMouseLeave: () => void;
}

/** Interactive remote canvas: status strip, frame/video, cursor, hints, overlay. */
export default memo(function RdpStage({
  t, status, inputEnabled, live, liveMode, lastUpdate, wsLive, screenData, liveError, liveInputError,
  qualityError, qualityNotice, stats, pointerUnavailable, isFullscreen, onExitFullscreen, onStop,
  nativeWidth, nativeHeight, mouseX, mouseY, showCursor,
  containerRef, imgRef, videoRef, regionCanvasRef, regionOn, regionError, cameraView, tileFrame, onImageLoad, onVideoPlaying,
  onClick, onContextMenu, onMouseDown, onPointerDown, onPointerMove, onPointerUp, onPointerCancel, onLostPointerCapture, onWheel, onMouseLeave,
}: RdpStageProps) {
  const statusConfig = {
    waiting: { tone: "muted" as const, label: t("agents.rdp_standby"), icon: undefined, pulse: false },
    capturing: { tone: "warning" as const, label: t("agents.rdp_starting"), icon: <Spinner size="xs" />, pulse: true },
    connected: { tone: "success" as const, label: t("agents.rdp_connected"), icon: undefined, pulse: true },
    reconnecting: { tone: "warning" as const, label: t("agents.rdp_reconnecting"), icon: <Spinner size="xs" />, pulse: true },
    error: { tone: "destructive" as const, label: t("agents.rdp_error"), icon: <TriangleAlert className="size-3" />, pulse: false },
  };
  const indicator = statusConfig[status];
  const inputNotice = liveInputError || qualityError;
  // The static (non-video) frame can be zoomed: operators needed to read a
  // small dialog without downloading the PNG. Wheel is deliberately not used
  // here - the wheel drives scroll, and the stage forwards wheel to the
  // remote screen for scrolling inside the target. Zoom is explicit.
  const [frameScale, setFrameScale] = useState(1);
  const viewOnly = (live || !!screenData) && !inputEnabled && status !== "waiting" && status !== "error";

  return (
    <Card className="overflow-hidden shadow-sm flex-1 flex flex-col min-h-0 rounded-lg">
      <div className="bg-muted/50 px-4 py-2.5 flex items-center justify-between border-b border-border shrink-0">
        <div className="flex items-center gap-2">
          <Users className="size-4" />
          <span className="text-sm font-medium text-foreground">{t("agents.rdp_interactive")}</span>
        </div>
        <div className="flex items-center gap-3 text-xs text-muted-foreground">
          <StageStatus tone={indicator.tone} label={indicator.label} icon={indicator.icon} pulse={indicator.pulse} />
          <span className="hidden sm:inline text-muted-foreground"><Clock className="size-4" />{lastUpdate}</span>
          {inputEnabled && (
            <Tooltip>
              <TooltipTrigger>
                <span className="ml-1 size-2 bg-success rounded-full animate-pulse" />
              </TooltipTrigger>
              <TooltipContent>{t("agents.rdp_monitoring_active")}</TooltipContent>
            </Tooltip>
          )}
          {wsLive && (
            <Tooltip>
              <TooltipTrigger>
                <span className="text-micro-sm text-chart-1 flex items-center gap-1"><Zap className="size-4" /> WS</span>
              </TooltipTrigger>
              <TooltipContent>{t("agents.rdp_ws_live")}</TooltipContent>
            </Tooltip>
          )}
          {inputEnabled && (
            <span className="text-micro-sm text-primary flex items-center gap-1">
              <Mouse className="size-4" /> {t("agents.rdp_interactive_label")}
            </span>
          )}
        </div>
      </div>

      <div
        ref={containerRef}
        role="region"
        aria-label={t("nav.beacon_rdp")}
        tabIndex={0}
        className="relative bg-card dark:bg-card flex-1 flex items-center justify-center overflow-hidden select-none focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        onClick={onClick}
        onContextMenu={onContextMenu}
        onMouseDown={onMouseDown}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={onPointerUp}
        onPointerCancel={onPointerCancel}
        onLostPointerCapture={onLostPointerCapture}
        onWheel={onWheel}
        onMouseLeave={onMouseLeave}
      >
        {live ? (
          <>
            {regionOn ? (
              <RegionCanvas
                frame={tileFrame}
                canvasRef={regionCanvasRef}
                label={t("nav.beacon_rdp")}
                waitingLabel={t("agents.rdp_region_waiting")}
              />
            ) : (
              <video
                ref={videoRef}
                className="max-w-full max-h-full object-contain bg-black"
                autoPlay
                playsInline
                muted
                onPlaying={onVideoPlaying}
              />
            )}
            {status === "connected" && <RdpStats t={t} stats={stats} />}
            {cameraView && (
              <div className="absolute bottom-3 left-3 flex items-center gap-2 text-xs-sm text-white/70 bg-black/50 backdrop-blur-sm px-3 py-1.5 rounded-lg pointer-events-none">
                <Mouse className="size-4" />{t("agents.rdp_camera_view_only")}
              </div>
            )}
            {regionOn && regionError && (
              <div className="absolute inset-x-4 bottom-16 rounded-lg bg-destructive/90 px-3 py-2 text-xs text-white shadow-lg">{regionError}</div>
            )}
            {inputEnabled && status !== "error" && (
              <div className="absolute bottom-3 left-3 flex items-center gap-2 text-xs-sm text-white/70 bg-black/50 backdrop-blur-sm px-3 py-1.5 rounded-lg pointer-events-none">
                <Mouse className="size-4" />{t("agents.rdp_click_to_interact")}
                <span className="text-white/40 mx-1">|</span>
                <Keyboard className="size-4" />{t("agents.rdp_keyboard_active")}
              </div>
            )}
          </>
        ) : liveMode ? (
          <EmptyState icon={Users} title={t("agents.rdp_standby")} message={t("agents.rdp_start_hint")} />
        ) : screenData ? (
          <>
            <div
              className={frameScale > 1 ? "absolute inset-0 overflow-auto" : "contents"}
            >
              <SafeImg
                ref={imgRef}
                src={safeImageSrc(screenData)}
                alt={t("nav.beacon_rdp")}
                className={frameScale > 1
                  ? "block object-contain"
                  : "max-w-full max-h-full object-contain"}
                style={frameScale > 1 ? { width: `${frameScale * 100}%`, height: `${frameScale * 100}%` } : undefined}
                draggable={false}
                loading="lazy"
                onLoad={(e) => {
                  const img = e.currentTarget;
                  onImageLoad(img.naturalWidth || nativeWidth, img.naturalHeight || nativeHeight);
                }}
              />
            </div>
            {showCursor && inputEnabled && (
              <div className="absolute pointer-events-none" style={{ left: mouseX, top: mouseY, width: 16, height: 16, transform: "translate(-2px, -2px)" }}>
                <svg width="16" height="16" viewBox="0 0 16 16" fill="none" className="drop-shadow-lg">
                  <path d="M1 1L6 15L8 9L14 8L1 1Z" fill="white" stroke="black" strokeWidth="1.5" strokeLinejoin="round" />
                </svg>
              </div>
            )}
            <div className="absolute bottom-3 right-3 z-10 flex items-center gap-1 rounded-full bg-black/55 px-1 py-1 backdrop-blur-sm">
              <Button variant="ghost" size="icon" className="size-6 rounded-full text-white hover:bg-white/20"
                onClick={(e) => { e.stopPropagation(); setFrameScale((v) => Math.max(0.5, Math.round((v - 0.25) * 100) / 100)); }}
                aria-label={t("agents.screen_zoom_out")} data-testid="rdp-zoom-out">
                <Minus className="size-3.5" />
              </Button>
              <span className="min-w-9 text-center text-micro-sm tabular-nums text-white/80" data-testid="rdp-zoom-readout">
                {Math.round(frameScale * 100)}%
              </span>
              <Button variant="ghost" size="icon" className="size-6 rounded-full text-white hover:bg-white/20"
                onClick={(e) => { e.stopPropagation(); setFrameScale((v) => Math.min(4, Math.round((v + 0.25) * 100) / 100)); }}
                aria-label={t("agents.screen_zoom_in")} data-testid="rdp-zoom-in">
                <Plus className="size-3.5" />
              </Button>
            </div>
            {inputEnabled && (
              <div className="absolute bottom-3 left-3 flex items-center gap-2 text-xs-sm text-white/70 bg-black/50 backdrop-blur-sm px-3 py-1.5 rounded-lg pointer-events-none">
                <Mouse className="size-4" />{t("agents.rdp_click_to_interact")}
                <span className="text-white/40 mx-1">|</span>
                <Keyboard className="size-4" />{t("agents.rdp_keyboard_active")}
              </div>
            )}
          </>
        ) : (
          <EmptyState icon={Users} title={t("agents.rdp_standby")} message={t("agents.rdp_start_hint")} />
        )}

        {isFullscreen && (
          <div className="absolute right-3 top-3 flex items-center gap-2">
            <Button variant="outline" size="sm" onClick={onExitFullscreen} aria-label={t("agents.rdp_exit_fullscreen")}>
              <Compass className="size-4" />{t("agents.rdp_exit_fullscreen")}
            </Button>
            <Button variant="destructive" size="sm" onClick={onStop} aria-label={t("agents.rdp_stop")}>
              <Square className="size-4" />{t("agents.rdp_stop")}
            </Button>
          </div>
        )}
        {viewOnly && (
          <div role="status" className="absolute bottom-3 left-3 rounded-lg bg-black/55 px-3 py-1.5 text-xs-sm text-white/80 backdrop-blur-sm pointer-events-none">
            {pointerUnavailable ? t("agents.rdp_pointer_unavailable") : t("agents.rdp_view_only")}
          </div>
        )}
        {status === "error" && liveError && (liveMode || live) && (
          <div className="absolute inset-x-4 bottom-4 rounded-lg bg-destructive/90 px-3 py-2 text-xs text-white shadow-lg">{liveError}</div>
        )}
        {inputNotice && (
          <div role="status" className="absolute inset-x-4 bottom-16 rounded-lg bg-warning/90 px-3 py-2 text-xs text-foreground shadow-lg pointer-events-none">
            {inputNotice}
          </div>
        )}
        {qualityNotice && (
          <div role="status" className="absolute inset-x-4 bottom-28 rounded-lg bg-black/65 px-3 py-2 text-xs text-white shadow-lg pointer-events-none">
            {qualityNotice}
          </div>
        )}
        {(status === "capturing" || status === "reconnecting") && (
          <div className="absolute inset-0 flex items-center justify-center bg-black/40 backdrop-blur-sm">
            <div className="flex flex-col items-center gap-3">
              <Spinner size="xl" color="white" />
              <span className="text-white text-sm font-medium">
                {status === "reconnecting" ? t("agents.rdp_reconnecting") : t("agents.rdp_starting_session")}
              </span>
            </div>
          </div>
        )}
      </div>
    </Card>
  );
});
