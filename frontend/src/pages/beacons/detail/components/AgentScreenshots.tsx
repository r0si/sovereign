
import { memo, useState } from "react";
import { Card } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { SafeImg } from "@/components/ui/safe-img";
import { ScreenStage, type ScreenZoom } from "@/components/ui/screen-stage";
import { Dialog, DialogContent } from "@/components/ui/dialog";
import { Link } from "react-router-dom";
import { Camera, ChevronLeft, ChevronRight, Maximize2, X } from "lucide-react";
import { useI18n } from "@/lib/i18n";

interface AgentScreenshotsProps {
  screenshots: string[];
  newScreenshots?: string[];
  agentId: string;
  lightboxIdx: number | null;
  onOpenLightbox: (idx: number) => void;
  onCloseLightbox: () => void;
  onPrevLightbox: () => void;
  onNextLightbox: () => void;
}

export default memo(function AgentScreenshots({
  screenshots, newScreenshots = [], agentId, lightboxIdx, onOpenLightbox,
  onCloseLightbox, onPrevLightbox, onNextLightbox,
}: AgentScreenshotsProps) {
  const { t } = useI18n();
  const [zoom, setZoom] = useState<ScreenZoom>("fit");
  const [scale, setScale] = useState(1);
  if (screenshots.length === 0) return null;

  const lightboxOpen = lightboxIdx !== null;
  const freshSet = new Set(newScreenshots);

  return (
    <>
      <Card className="mb-(--page-gap) overflow-hidden border-border/70 bg-card/90 shadow-sm">
        <div className="h-1 w-full bg-gradient-to-r from-primary via-chart-2 to-chart-1" />
        <div className="px-4 py-3 border-b border-border/70 flex items-center justify-between">
          <h3 className="text-sm font-semibold text-foreground flex items-center gap-2"><Camera className="size-3.5 text-primary" />{t("agents.screenshots_title")} <span className="rounded-full border border-border/70 bg-muted/40 px-2 py-0.5 text-micro-sm font-normal text-muted-foreground">({screenshots.length})</span></h3>
          <div className="flex items-center gap-3">
            <Link to={`/beacons/${agentId}/screen`} className="text-xs text-primary hover:underline">{t("agents.screenshots_open_monitor")} &rarr;</Link>
            <Link to={`/loot?tab=screenshots&agent_id=${agentId}`} className="text-xs text-primary hover:underline">{t("agents.screenshots_view_all")} &rarr;</Link>
          </div>
        </div>
        <div className="p-3">
          <div className="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 xl:grid-cols-6 gap-2">
            {screenshots.slice(0, 12).map((fn, i) => (
<Button key={fn} variant="ghost" onClick={() => onOpenLightbox(i)} className="group relative aspect-video rounded-lg border border-border/70 bg-muted/30 p-0 h-auto overflow-hidden shadow-sm transition-all duration-200 hover:-translate-y-0.5 hover:shadow-md">
                <SafeImg src={`/screenshots/${agentId}/${fn}`} alt={`${t("agents.screen_alt_thumb")}: ${fn}`} className="w-full h-full object-cover transition-transform duration-300 group-hover:scale-105" loading="lazy" />
                {freshSet.has(fn) && (
                  <span className="absolute top-1.5 left-1.5"><Badge className="px-1.5 py-0 text-micro-sm">{t("agents.screenshots_new")}</Badge></span>
                )}
                <div className="absolute inset-0 bg-gradient-to-t from-black/45 via-black/0 to-transparent opacity-0 transition-opacity group-hover:opacity-100" />
                <div className="absolute inset-0 flex items-center justify-center opacity-0 transition-opacity group-hover:opacity-100">
                  <span className="flex size-8 items-center justify-center rounded-full bg-black/40 text-white backdrop-blur-sm">
                    <Maximize2 className="size-4" />
                  </span>
                </div>
              </Button>
            ))}
          </div>
        </div>
      </Card>

      {lightboxOpen && (
        <Dialog open={true} onOpenChange={onCloseLightbox}>
          <DialogContent size="full" className="bg-transparent border-0 p-0 shadow-none" showCloseButton={false}>
            <div className="relative mx-auto max-w-[92vw] max-h-[88vh]">
              <Button variant="ghost" size="icon-lg" onClick={onPrevLightbox} className="absolute left-3 top-1/2 -translate-y-1/2 rounded-full bg-black/50 hover:bg-black/70 text-white backdrop-blur-sm" disabled={lightboxIdx === 0} aria-label={t("agents.screenshots_prev")}><ChevronLeft className="size-4" /></Button>
              <div className="h-[82vh] w-[92vw]">
                <ScreenStage
                  src={`/screenshots/${agentId}/${screenshots[lightboxIdx!]}`}
                  alt={`${t("agents.screen_alt_full")} ${lightboxIdx! + 1}/${screenshots.length}`}
                  t={t}
                  zoom={zoom}
                  scale={scale}
                  onScaleChange={setScale}
                  onZoomChange={setZoom}
                  controls
                  loading="lazy"
                />
              </div>
              <div className="absolute left-1/2 bottom-3 -translate-x-1/2 rounded-full bg-black/55 px-3 py-1 text-xs-sm text-white/80 backdrop-blur-sm">
                {lightboxIdx! + 1} / {screenshots.length}
              </div>
              <Button variant="ghost" size="icon-lg" onClick={onNextLightbox} className="absolute right-3 top-1/2 -translate-y-1/2 rounded-full bg-black/50 hover:bg-black/70 text-white backdrop-blur-sm" disabled={lightboxIdx! >= screenshots.length - 1} aria-label={t("agents.screenshots_next")}><ChevronRight className="size-4" /></Button>
              <Button variant="ghost" size="icon" onClick={onCloseLightbox} className="absolute top-3 right-3 rounded-full bg-black/50 hover:bg-black/70 text-white backdrop-blur-sm" aria-label={t("agents.screenshots_close")}><X className="size-4" /></Button>
            </div>
          </DialogContent>
        </Dialog>
)}
    </>
  );
})
