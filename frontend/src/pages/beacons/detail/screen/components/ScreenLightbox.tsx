import { memo } from "react";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent } from "@/components/ui/dialog";
import { ScreenStage, type ScreenZoom } from "@/components/ui/screen-stage";
import { Download, X } from "lucide-react";

type TKey = (key: string, params?: Record<string, string | number>) => string;

interface ScreenLightboxProps {
  t: TKey;
  open: boolean;
  image: string;
  resolution?: { width: number; height: number } | null;
  zoom: ScreenZoom;
  scale: number;
  onZoomChange: (zoom: ScreenZoom) => void;
  onScaleChange: (scale: number) => void;
  onClose: () => void;
  onDownload: () => void;
}

/** Fullscreen capture viewer. Shares the page's size mode, so Fit/Fill/1:1
 * keeps working at fullscreen instead of snapping back to a frozen frame. */
export default memo(function ScreenLightbox({
  t, open, image, resolution, zoom, scale, onZoomChange, onScaleChange, onClose, onDownload,
}: ScreenLightboxProps) {
  return (
    <Dialog open={open} onOpenChange={(v) => { if (!v) onClose(); }}>
      <DialogContent size="full" showCloseButton={false} className="max-h-[95vh] border-0 bg-transparent p-0 ring-0">
        <div className="absolute right-2 top-2 z-10 flex items-center gap-2">
          <Button size="icon" variant="secondary" aria-label={t("agents.screen_download")} onClick={onDownload}>
            <Download className="size-4" />
          </Button>
          <Button size="icon" variant="secondary" aria-label={t("common.close")} onClick={onClose}>
            <X className="size-4" />
          </Button>
        </div>
        <div className="flex h-[90vh] w-full items-center justify-center rounded-lg bg-black/40">
          <ScreenStage
            src={image}
            alt={t("agents.screen_alt_full")}
            t={t}
            resolution={resolution}
            zoom={zoom}
            scale={scale}
            onScaleChange={onScaleChange}
            onZoomChange={onZoomChange}
            controls
            loading="eager"
          />
        </div>
      </DialogContent>
    </Dialog>
  );
});
