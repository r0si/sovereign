
import { useState } from "react";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { Link } from "react-router-dom";
import { Button } from "@/components/ui/button";
import { ChevronDown, X } from "lucide-react";
import { useI18n } from "@/lib/i18n";
import { useAppStore } from "@/lib/store";
import { Collapsible, CollapsibleTrigger, CollapsibleContent } from "@/components/ui/collapsible";
import { bannerSurface } from "@/components/ui/banner";
import { StatusDot } from "@/components/ui/status-dot";

export default function AgentStatusBanner() {
  const [dismissedSig, setDismissedSig] = useState<string | null>(null);
  const [expanded, setExpanded] = useState(false);
  const { t } = useI18n();
  const counts = useAppStore((s) => s.stats);

  if (!counts) return null;
  const stale = counts.stale_count || 0;
  const offline = counts.offline_count || 0;
  const online = counts.online_count || 0;
  if (stale === 0 && offline === 0) return null;

  const sig = `${offline}-${stale}`;
  if (dismissedSig === sig) return null;

  const hasOffline = offline > 0;
  const hasStale = stale > 0;

  return (
    <div className="w-full">
      <div className={bannerSurface("warning")} aria-live="polite">
        <Collapsible open={expanded} onOpenChange={setExpanded}>
        <div className="flex items-center gap-3 px-4 py-2.5">
          <span className="relative flex size-2.5 shrink-0">
            <span className="absolute inline-flex h-full w-full rounded-full bg-warning opacity-75"></span>
            <span className="relative inline-flex rounded-full size-2.5 bg-warning"></span>
          </span>

          <div className="flex-1 flex items-center gap-2 flex-wrap text-sm">
            {hasOffline && (
              <Link to="/beacons?status=offline" className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-lg bg-destructive/10 text-destructive-ink hover:bg-destructive/20 dark:hover:bg-destructive/15 transition-colors font-medium text-xs">
                <StatusDot tone="destructive" size="xs" />
                {offline} {t("status_banner.offline")}
              </Link>
            )}
            {hasStale && (
              <Link to="/beacons?status=stale" className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-lg bg-warning/15 text-warning-ink hover:bg-warning/25 dark:bg-warning/10 dark:hover:bg-warning/20 transition-colors font-medium text-xs">
                <StatusDot tone="warning" size="xs" />
                {stale} {t("status_banner.stale")}
              </Link>
            )}
            <span className="text-warning-ink text-xs">
              — {t("status_banner.commands_paused")}{online > 0 ? `, ${online} ${t("status_banner.online")}` : ""}
            </span>
          </div>

          <CollapsibleTrigger render={<Button variant="ghost" size="icon-xs" className="shrink-0 text-warning-ink hover:text-warning-ink/80" aria-label={t("status_banner.toggle_details")} />}>
            <ChevronDown className="size-3" />
          </CollapsibleTrigger>

          <Tooltip>
            <TooltipTrigger render={<Button variant="ghost" size="icon-xs" onClick={() => setDismissedSig(sig)} className="shrink-0 text-warning-ink/80 hover:text-warning-ink" aria-label={t("status_banner.dismiss")} />}>
              <X className="size-3" />
            </TooltipTrigger>
            <TooltipContent>{t("status_banner.dismiss_hint")}</TooltipContent>
          </Tooltip>
        </div>

        <CollapsibleContent>
          <div className="px-4 pb-3 pt-0 text-xs text-warning-ink leading-relaxed border-t border-warning/20">
            <p className="mt-2">
              {t("status_banner.expanded_message")}
            </p>
            <div className="mt-2 flex items-center gap-2">
              <Link to="/beacons?status=offline" className="text-warning-ink hover:text-warning-ink/80 underline underline-offset-2 transition-colors">
                {t("status_banner.view_offline")}
              </Link>
              <span className="text-warning-ink/60">|</span>
              <Link to="/beacons?status=stale" className="text-warning-ink hover:text-warning-ink/80 underline underline-offset-2 transition-colors">
                {t("status_banner.view_stale")}
              </Link>
            </div>
          </div>
        </CollapsibleContent>
        </Collapsible>
      </div>
    </div>
  );
}
