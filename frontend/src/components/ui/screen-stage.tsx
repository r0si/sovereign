import { memo, useCallback, useEffect, useRef, useState } from "react";
import { Maximize, Maximize2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { SafeImg } from "@/components/ui/safe-img";
import { safeImageSrc } from "@/lib/safeUrl";
import { cn } from "@/lib/utils";

type TKey = (key: string, params?: Record<string, string | number>) => string;

/**
 * How the frame is sized inside the stage:
 * - fit:   the whole screenshot is visible (letterboxed)
 * - fill:  the frame fills the stage, cropping the overflow
 * - actual: 1:1 pixels, scrolled/panned when the capture is larger
 */
export type ScreenZoom = "fit" | "fill" | "actual";

export interface ScreenStageProps {
  src: string;
  alt: string;
  t: TKey;
  /** Native capture size; used for the 1:1 mode and the aspect box. */
  resolution?: { width: number; height: number } | null;
  zoom: ScreenZoom;
  onZoomChange: (zoom: ScreenZoom) => void;
  /** Extra class for the <img>. */
  className?: string;
  /** Draw the fit/fill/1:1 + fullscreen controls. */
  controls?: boolean;
  /** Invoked by the fullscreen button; the parent decides (dialog/lightbox). */
  onFullscreen?: () => void;
  loading?: "eager" | "lazy";
}

/**
 * A screenshot stage whose WINDOW size can be changed, the way a video player
 * can be resized to fit, fill, or show 1:1: the operator picks how much of the
 * panel the frame occupies instead of scrolling a frozen image.
 *
 * This is deliberately not image-internal wheel zoom. The monitor, the
 * lightboxes and the loot gallery all rendered a static <img>; the request was
 * to grow/shrink the viewing window itself, so the control lives here and every
 * screenshot surface shares it.
 *
 * 1:1 mode is the one place panning matters: a 1920x1080 capture cannot fit a
 * panel at native pixels, so the stage scrolls and supports drag-to-pan.
 */
function ScreenStageInner({
  src,
  alt,
  t,
  resolution,
  zoom,
  onZoomChange,
  className,
  controls = false,
  onFullscreen,
  loading = "eager",
}: ScreenStageProps) {
  const scrollRef = useRef<HTMLDivElement>(null);
  const dragRef = useRef<{ x: number; y: number; left: number; top: number } | null>(null);
  const [dragging, setDragging] = useState(false);

  // A new frame must not keep the previous frame's scroll position.
  useEffect(() => {
    const node = scrollRef.current;
    if (node && zoom === "actual") {
      // Assigning is what every browser honours and what jsdom implements;
      // scrollTo is absent in a DOM-less test environment.
      node.scrollLeft = 0;
      node.scrollTop = 0;
    }
  }, [src, zoom]);

  const onPointerDown = useCallback(
    (event: React.PointerEvent<HTMLDivElement>) => {
      if (zoom !== "actual" || event.button !== 0) return;
      const node = scrollRef.current;
      if (!node) return;
      dragRef.current = { x: event.clientX, y: event.clientY, left: node.scrollLeft, top: node.scrollTop };
      setDragging(true);
      node.setPointerCapture(event.pointerId);
    },
    [zoom],
  );

  const onPointerMove = useCallback((event: React.PointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    const node = scrollRef.current;
    if (!drag || !node) return;
    node.scrollLeft = drag.left - (event.clientX - drag.x);
    node.scrollTop = drag.top - (event.clientY - drag.y);
  }, []);

  const endDrag = useCallback((event: React.PointerEvent<HTMLDivElement>) => {
    dragRef.current = null;
    setDragging(false);
    const node = scrollRef.current;
    if (node?.hasPointerCapture(event.pointerId)) node.releasePointerCapture(event.pointerId);
  }, []);

  return (
    <div className="relative flex h-full w-full flex-col overflow-hidden">
      <div
        ref={scrollRef}
        className={cn(
          "flex-1",
          zoom === "actual" ? "overflow-auto" : "overflow-hidden",
          zoom === "actual" && (dragging ? "cursor-grabbing" : "cursor-grab"),
        )}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={endDrag}
        onPointerCancel={endDrag}
        data-testid="screen-stage"
        data-zoom={zoom}
      >
        {/* 1:1 renders the img directly at native pixels inside the scroll
            box: wrapping it in a sized div left the img as a flex item with no
            height, so it collapsed to a text line. fit/fill use the absolute
            contain/cover box, which is the reliable fill for any aspect. */}
        {zoom === "actual" ? (
          <SafeImg
            src={safeImageSrc(src)}
            alt={alt}
            width={resolution?.width || undefined}
            height={resolution?.height || undefined}
            className={cn("block max-w-none", className)}
            loading={loading}
            decoding="async"
            draggable={false}
          />
        ) : (
          <div className="relative h-full w-full">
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
            {(["fit", "fill", "actual"] as const).map((mode) => (
              <Button
                key={mode}
                variant="ghost"
                size="sm"
                className={cn(
                  "h-7 px-2 text-micro-sm",
                  zoom === mode ? "bg-primary/10 text-primary" : "text-muted-foreground",
                )}
                onClick={(event) => {
                  event.stopPropagation();
                  onZoomChange(mode);
                }}
                aria-pressed={zoom === mode}
                data-testid={`zoom-${mode}`}
              >
                {t(`agents.screen_zoom_${mode}`)}
              </Button>
            ))}
          </div>
          {onFullscreen && (
            <>
              <Button
                variant="ghost"
                size="icon"
                className="pointer-events-auto size-7 rounded-full"
                onClick={(event) => {
                  event.stopPropagation();
                  onFullscreen();
                }}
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
