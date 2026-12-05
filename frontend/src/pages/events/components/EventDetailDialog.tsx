import { memo, useState } from "react";
import { Link } from "react-router-dom";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { StatusBadge } from "@/components/ui/status-indicator";
import { Check, Copy, ExternalLink, Filter } from "lucide-react";
import { formatTime } from "@/lib/utils";
import type { UnifiedEvent, UnifiedSource } from "./types";
import { getEventSource, serializeEventsToJson } from "./event-registry";

type TKey = (key: string, params?: Record<string, string | number>) => string;

interface EventDetailDialogProps {
  t: TKey;
  event: UnifiedEvent | null;
  onClose: () => void;
  onFilterSource?: (source: UnifiedSource) => void;
  onFilterQuery?: (query: string) => void;
}

/** Detail inspector modal for a single UnifiedEvent row. */
export default memo(function EventDetailDialog({
  t,
  event,
  onClose,
  onFilterSource,
  onFilterQuery,
}: EventDetailDialogProps) {
  const [copied, setCopied] = useState(false);

  if (!event) {
    return (
      <Dialog open={false} onOpenChange={() => {}}>
        <DialogContent size="lg" />
      </Dialog>
    );
  }

  const src = getEventSource(event.source);
  const Icon = src.icon;

  const handleCopyJson = async () => {
    try {
      await navigator.clipboard?.writeText(serializeEventsToJson([event]));
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      // Ignore clipboard failures in restricted contexts.
    }
  };

  return (
    <Dialog open={true} onOpenChange={(open) => { if (!open) onClose(); }}>
      <DialogContent size="lg">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2.5 pr-8">
            <span className={`flex size-7 shrink-0 items-center justify-center rounded-lg ${src.style.iconBg} ${src.style.iconText}`}>
              <Icon className="size-4" />
            </span>
            <span className="min-w-0 truncate">{event.title}</span>
            {event.status && <StatusBadge status={event.status} />}
          </DialogTitle>
        </DialogHeader>

        <div className="grid grid-cols-1 gap-3 rounded-xl border border-border/75 bg-muted/35 p-3.5 text-xs sm:grid-cols-2">
          <div className="space-y-0.5">
            <div className="text-muted-foreground">{t("events.detail_source")}</div>
            <div className="font-medium text-foreground">{t(src.labelKey)}</div>
          </div>
          <div className="space-y-0.5">
            <div className="text-muted-foreground">{t("events.detail_time")}</div>
            <div className="font-mono text-foreground">{event.at ? formatTime(event.at) : "—"}</div>
          </div>
          <div className="space-y-0.5">
            <div className="text-muted-foreground">{t("events.detail_kind")}</div>
            <div>
              <Badge variant="outline" className="font-mono text-micro-sm">{event.kind}</Badge>
            </div>
          </div>
          <div className="space-y-0.5">
            <div className="text-muted-foreground">{t("events.detail_id")}</div>
            <div className="truncate font-mono text-foreground" title={event.id}>{event.id}</div>
          </div>
          {event.agentId && (
            <div className="space-y-0.5 sm:col-span-2">
              <div className="text-muted-foreground">{t("events.detail_beacon")}</div>
              <div className="flex items-center gap-2">
                <Link
                  to={`/beacons/${event.agentId}`}
                  onClick={onClose}
                  className="inline-flex items-center gap-1 font-mono text-primary hover:underline"
                >
                  {event.agentName || event.agentId}
                  <ExternalLink className="size-3" />
                </Link>
                {event.agentName && (
                  <span className="truncate font-mono text-micro-sm text-muted-foreground" title={event.agentId}>
                    {event.agentId}
                  </span>
                )}
              </div>
            </div>
          )}
          {event.user && (
            <div className="space-y-0.5">
              <div className="text-muted-foreground">{t("events.detail_user")}</div>
              <div className="truncate font-medium text-foreground">{event.user}</div>
            </div>
          )}
          {event.ip && (
            <div className="space-y-0.5">
              <div className="text-muted-foreground">{t("events.detail_ip")}</div>
              <div className="font-mono text-foreground">{event.ip}</div>
            </div>
          )}
        </div>

        <div className="space-y-1.5">
          <div className="flex items-center justify-between">
            <div className="text-xs font-medium text-muted-foreground">{t("events.detail_payload")}</div>
            {event.success !== undefined && (
              <span className={`text-micro-sm font-medium ${event.success ? "text-success-ink" : "text-destructive-ink"}`}>
                {event.success ? t("events.detail_success") : t("events.detail_failed")}
              </span>
            )}
          </div>
          <pre className="max-h-72 overflow-auto whitespace-pre-wrap break-words rounded-xl border border-border/75 bg-muted/40 p-3.5 font-mono text-xs leading-relaxed text-foreground scrollbar-thin">
            {event.detail || "—"}
          </pre>
        </div>

        <DialogFooter showCloseButton>
          {onFilterSource && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                onFilterSource(event.source);
                onClose();
              }}
            >
              <Filter className="size-3.5" />
              {t("events.filter_by_source")}
            </Button>
          )}
          {event.agentId && onFilterQuery && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                onFilterQuery(event.agentId || "");
                onClose();
              }}
            >
              <Filter className="size-3.5" />
              {t("events.filter_by_beacon")}
            </Button>
          )}
          <Button type="button" variant="secondary" size="sm" onClick={() => void handleCopyJson()}>
            {copied ? <Check className="size-3.5 text-success-ink" /> : <Copy className="size-3.5" />}
            {copied ? t("events.copied") : t("events.copy_json")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
});
