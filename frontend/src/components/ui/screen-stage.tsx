import { memo, useCallback, useEffect, useRef, useState } from "react";
import { Maximize, Maximize2, Minus, Plus, RotateCcw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { SafeImg } from "@/components/ui/safe-img";
import { safeImageSrc } from "@/lib/safeUrl";
import { cn } from "@/lib/utils";

type TKey = (key: string, params?: Record<string, string | number>) => string;

/**
 * How the frame is sized inside the stage:
 * - fit:  the whole screenshot is visible (letterboxed)
 * - fill: the frame fills the stage, cropping the overflow
 * - custom: a numeric scale of the fitted size (0.5x .. 4x), pannable
 */
export type ScreenZoom = "fit" | "fill" | "custom";

export const ZOOM_MIN = 0.5;
export const ZOOM_MAX = 4;

export interface ScreenStageProps {
  src: string;
  alt: string;
  t: TKey;
  /** Native capture size; shown in the readout and used for the aspect box. */
  resolution?: { width: number; height: number } | null;
  zoom: ScreenZoom;
  onZoomChange: (zoom: ScreenZoom) => void;
  /** Active scale while zoom === "custom" (1 = fitted size). */
  scale?: number;
  onScaleChange?: (scale: number) => void;
  className?: string;
  /** Draw the size controls. */
  controls?: boolean;
  onFullscreen?: () => void;
  loading?: "eager" | "lazy";
}

const clampScale = (value: number) => Math.min(ZOOM_MAX, Math.max(ZOOM_MIN, Math.round(value * 100) / 100));

/**
 * A screenshot stage whose view can be grown and shrunk like a video player:
 * Fit to the panel, Fill the panel, or a continuous 50%..400% zoom that pans by
 * dragging. The control belongs to the stage so every capture surface (monitor,
 * both lightboxes, loot gallery) behaves the same.
 *
 * Zoom past 100% and 1:1 both pan. At 100% or below, a press without movement
 * still reaches the parent as a click, so click-to-open and click-to-interact
 * keep working.
 */
function ScreenStageInner({
  src,
  alt,
  t,
  resolution,
  zoom,
  onZoomChange,
  scale = 1,
  onScaleChange,
  className,
  controls = false,
  onFullscreen,
  loading = "eager",
}: ScreenStageProps) {
  const scrollRef = useRef<HTMLDivElement>(null);
  const dragRef = useRef<{ x: number; y: number; left: number; top: number; moved: boolean } | null>(null);
  const [dragging, setDragging] = useState(false);

  const pannable = zoom !== "fit" && (zoom === "fill" || scale > 1);

  // A new frame starts at the top-left of its own content, not the previous
  // frame's scroll offset.
  useEffect(() => {
    const node = scrollRef.current;
    if (node && pannable) {
      node.scrollLeft = 0;
      node.scrollTop = 0;
    }
  }, [src, zoom, pannable]);

  const onPointerDown = useCallback(
    (event: React.PointerEvent<HTMLDivElement>) => {
      if (!pannable || event.button !== 0) return;
      const node = scrollRef.current;
      if (!node) return;
      dragRef.current = { x: event.clientX, y: event.clientY, left: node.scrollLeft, top: node.scrollTop, moved: false };
      setDragging(true);
      node.setPointerCapture(event.pointerId);
    },
    [pannable],
  );

  const onPointerMove = useCallback((event: React.PointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    const node = scrollRef.current;
    if (!drag || !node) return;
    const dx = event.clientX - drag.x;
    const dy = event.clientY - drag.y;
    if (Math.abs(dx) > 2 || Math.abs(dy) > 2) drag.moved = true;
    node.scrollLeft = drag.left - dx;
    node.scrollTop = drag.top - dy;
  }, []);

  const endDrag = useCallback((event: React.PointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    dragRef.current = null;
    setDragging(false);
    const node = scrollRef.current;
    if (node?.hasPointerCapture(event.pointerId)) node.releasePointerCapture(event.pointerId);
    // A drag that moved must not also register as a click on the parent.
    if (drag?.moved) {
      event.stopPropagation();
    }
  }, []);

  const setCustom = useCallback(
    (next: number) => {
      onScaleChange?.(clampScale(next));
      onZoomChange("custom");
    },
    [onScaleChange, onZoomChange],
  );

  const activePercent = zoom === "fit" ? null : zoom === "fill" ? null : Math.round(scale * 100);

  return (
    <div className="relative flex h-full w-full flex-col overflow-hidden">
      <div
        ref={scrollRef}
        className={cn(
          "relative flex-1",
          pannable ? "overflow-auto" : "overflow-hidden",
          pannable && (dragging ? "cursor-grabbing" : "cursor-grab"),
        )}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={endDrag}
        onPointerCancel={endDrag}
        data-testid="screen-stage"
        data-zoom={zoom}
        data-scale={scale}
      >
        {zoom === "custom" ? (
          // Custom zoom lays the image out at its computed size and lets the
          // scroll box pan it. An absolutely-positioned img would be pinned to
          // the box and never scroll.
          <div
            className="mx-auto"
            style={resolution ? { width: `${resolution.width * scale}px`, height: `${resolution.height * scale}px` } : undefined}
          >
            <SafeImg
              src={safeImageSrc(src)}
              alt={alt}
              className={cn("block h-full w-full object-fill", className)}
              loading={loading}
              decoding="async"
              draggable={false}
            />
          </div>
        ) : (
          <div className="absolute inset-0">
            <SafeImg
              src={safeImageSrc(src)}
              alt={alt}
              className={cn("absolute inset-0 h-full w-full", zoom === "fill" ? "object-cover" : "object-contain", className)}
              loading={loading}
              decoding="async"
              draggable={false}
            />
          </div>
        )}
      </div>

      {controls && (
        <div className="pointer-events-none absolute bottom-2 right-2 z-10 flex items-center gap-1 rounded-full bg-background/85 p-1 shadow ring-1 ring-border backdrop-blur">
          <div className="pointer-events-auto flex items-center gap-0.5" role="group" aria-label={t("agents.screen_zoom")}>
            <Button
              variant="ghost"
              size="sm"
              className={cn("h-7 px-2 text-micro-sm", zoom === "fit" ? "bg-primary/10 text-primary" : "text-muted-foreground")}
              onClick={(event) => { event.stopPropagation(); onZoomChange("fit"); }}
              aria-pressed={zoom === "fit"}
              data-testid="zoom-fit"
            >
              {t("agents.screen_zoom_fit")}
            </Button>
            <Button
              variant="ghost"
              size="sm"
              className={cn("h-7 px-2 text-micro-sm", zoom === "fill" ? "bg-primary/10 text-primary" : "text-muted-foreground")}
              onClick={(event) => { event.stopPropagation(); onZoomChange("fill"); }}
              aria-pressed={zoom === "fill"}
              data-testid="zoom-fill"
            >
              {t("agents.screen_zoom_fill")}
            </Button>
            <span className="mx-0.5 h-4 w-px bg-border" aria-hidden="true" />
            <Button
              variant="ghost"
              size="icon"
              className="size-7 rounded-full"
              onClick={(event) => { event.stopPropagation(); setCustom((zoom === "custom" ? scale : 1) - 0.25); }}
              disabled={zoom === "custom" && scale <= ZOOM_MIN}
              aria-label={t("agents.screen_zoom_out")}
              data-testid="zoom-out"
            >
              <Minus className="size-3.5" />
            </Button>
            <span
              className="min-w-10 text-center text-micro-sm tabular-nums text-muted-foreground"
              aria-live="polite"
              data-testid="zoom-readout"
            >
              {activePercent ? `${activePercent}%` : zoom === "fill" ? t("agents.screen_zoom_fill") : t("agents.screen_zoom_fit")}
            </span>
            <Button
              variant="ghost"
              size="icon"
              className="size-7 rounded-full"
              onClick={(event) => { event.stopPropagation(); setCustom((zoom === "custom" ? scale : 1) + 0.25); }}
              disabled={zoom === "custom" && scale >= ZOOM_MAX}
              aria-label={t("agents.screen_zoom_in")}
              data-testid="zoom-in"
            >
              <Plus className="size-3.5" />
            </Button>
            <Button
              variant="ghost"
              size="icon"
              className="size-7 rounded-full"
              onClick={(event) => { event.stopPropagation(); onZoomChange("fit"); }}
              disabled={zoom === "fit"}
              aria-label={t("agents.screen_zoom_reset")}
              data-testid="zoom-reset"
            >
              <RotateCcw className="size-3.5" />
            </Button>
          </div>
          {onFullscreen && (
            <>
              <Button
                variant="ghost"
                size="icon"
                className="pointer-events-auto size-7 rounded-full"
                onClick={(event) => { event.stopPropagation(); onFullscreen(); }}
                aria-label={t("agents.screen_fullscreen")}
                data-testid="stage-fullscreen"
              >
                <Maximize className="size-3.5" />
              </Button>
              <Maximize2 className="ml-0.5 mr-1 hidden size-3 text-muted-foreground sm:block" aria-hidden="true" />
            </>
          )}
        </div>
      )}
    </div>
  );
}

export const ScreenStage = memo(ScreenStageInner);
export default ScreenStage;
