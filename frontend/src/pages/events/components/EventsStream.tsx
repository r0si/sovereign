import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { useI18n } from "@/lib/i18n";
import { useApiResource } from "@/lib/hooks/useApiResource";
import { POLL } from "@/lib/polling";
import { useWS } from "@/lib/wsContext";
import { subscribeTyped } from "@/lib/typed-ws";
import { TIMELINE_EVENTS } from "@/lib/ws-events";
import { formatTime } from "@/lib/utils";
import { downloadText } from "@/lib/download";
import { DataState } from "@/components/ui/data-state";
import { Card } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { PageToolbar } from "@/components/ui/page-toolbar";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { SearchInput } from "@/components/SearchInput";
import { StatusBadge } from "@/components/ui/status-indicator";
import {
  AlertTriangle,
  Download,
  Pause,
  Play,
  Radio,
  RefreshCw,
  X,
} from "lucide-react";
import {
  EVENT_TIME_WINDOWS,
  type EventTimeWindow,
  type UnifiedEvent,
  type UnifiedSource,
} from "./types";
import {
  EVENT_SOURCES,
  fetchRegisteredEventSources,
  getEventSource,
  serializeEventsToCsv,
  serializeEventsToJson,
  type FetchedEventStream,
} from "./event-registry";
import { countEventSources, filterUnified } from "./merge-events";
import { mergePolledWithLive, unifiedFromWS, upsertLiveEvent } from "./ws-to-event";
import EventDetailDialog from "./EventDetailDialog";
import { useInteractStore } from "@/lib/interact-store";

// How many event rows are rendered before the operator has to ask for more.
const PAGE_SIZE = 80;

const WINDOW_LABEL_KEYS: Record<EventTimeWindow, string> = {
  all: "events.window_all",
  "15m": "events.window_15m",
  "1h": "events.window_1h",
  "24h": "events.window_24h",
};

export default function EventsStream() {
  const { t } = useI18n();
  const { connected } = useWS();
  const [query, setQuery] = useState("");
  const [sourceFilter, setSourceFilter] = useState<UnifiedSource | "all">("all");
  const [timeWindow, setTimeWindow] = useState<EventTimeWindow>("all");
  const [paused, setPaused] = useState(false);
  const [pausedQueueCount, setPausedQueueCount] = useState(0);
  const [inspected, setInspected] = useState<UnifiedEvent | null>(null);
  const [live, setLive] = useState<UnifiedEvent[]>([]);
  const dockAgentId = useInteractStore((s) => s.agentId);
  const [followSession, setFollowSession] = useState(true);

  const liveBuffer = useRef<UnifiedEvent[]>([]);
  const pausedBuffer = useRef<UnifiedEvent[]>([]);
  const pausedRef = useRef(false);
  const rafId = useRef<number | null>(null);

  useEffect(() => {
    pausedRef.current = paused;
  }, [paused]);

  const flushLive = useCallback(() => {
    rafId.current = null;
    const incoming = liveBuffer.current;
    liveBuffer.current = [];
    if (incoming.length === 0) return;
    setLive((prev) => incoming.reduce((next, ev) => upsertLiveEvent(next, ev), prev));
  }, []);

  const togglePaused = useCallback(() => {
    setPaused((prev) => {
      const next = !prev;
      if (!next && pausedBuffer.current.length > 0) {
        const queued = pausedBuffer.current;
        pausedBuffer.current = [];
        setPausedQueueCount(0);
        setLive((cur) => queued.reduce((acc, ev) => upsertLiveEvent(acc, ev), cur));
      }
      return next;
    });
  }, []);

  const { data, loading, error, refresh } = useApiResource<FetchedEventStream>({
    fetcher: () => fetchRegisteredEventSources(EVENT_SOURCES, t),
    pollMs: paused ? 0 : (connected ? POLL.events : POLL.eventsFallback),
    errorMessage: t("events.load_failed"),
  });

  const failedSourceIds = useMemo(() => new Set(data?.failedSourceIds ?? []), [data?.failedSourceIds]);
  const partialFailureLabels = data?.partialFailureLabels ?? [];

  useEffect(() => {
    const unsub = subscribeTyped(TIMELINE_EVENTS, (msg) => {
      const ev = unifiedFromWS(msg);
      if (!ev) return;
      if (pausedRef.current) {
        pausedBuffer.current.push(ev);
        setPausedQueueCount(pausedBuffer.current.length);
        return;
      }
      liveBuffer.current.push(ev);
      if (rafId.current === null) {
        rafId.current = requestAnimationFrame(flushLive);
      }
    });
    return () => {
      unsub();
      if (rafId.current !== null) {
        cancelAnimationFrame(rafId.current);
        rafId.current = null;
      }
    };
  }, [flushLive]);

  const mergedRows = useMemo(
    () => mergePolledWithLive(data?.events ?? [], live),
    [data?.events, live],
  );

  const rows = useMemo(
    () =>
      filterUnified(
        mergedRows,
        sourceFilter,
        query,
        followSession ? dockAgentId : null,
        timeWindow,
      ),
    [mergedRows, sourceFilter, query, followSession, dockAgentId, timeWindow],
  );

  // The feed is unbounded (registered sources plus the live socket), so only
  // the first PAGE_SIZE rows are rendered. visibleCount is deliberately NOT
  // reset when rows changes so polling never collapses an expanded feed.
  const [visibleCount, setVisibleCount] = useState(PAGE_SIZE);
  const visible = useMemo(() => rows.slice(0, visibleCount), [rows, visibleCount]);
  const hidden = rows.length - visible.length;

  const counts = useMemo(() => countEventSources(mergedRows), [mergedRows]);
  const hasActiveFilters = sourceFilter !== "all" || query.trim().length > 0 || timeWindow !== "all";

  const clearFilters = () => {
    setSourceFilter("all");
    setQuery("");
    setTimeWindow("all");
  };

  return (
    <div className="flex flex-col gap-4">
      <PageToolbar
        primary={
          <>
            <Button
              type="button"
              variant={paused ? "default" : "outline"}
              size="sm"
              onClick={togglePaused}
              className="gap-1.5"
            >
              {paused ? <Play className="size-3.5" /> : <Pause className="size-3.5" />}
              {paused ? t("events.resume") : t("events.pause")}
              {paused && pausedQueueCount > 0 && (
                <Badge variant="secondary" className="ml-0.5 px-1.5 py-0 font-mono text-micro-sm">
                  +{pausedQueueCount}
                </Badge>
              )}
            </Button>
            <DropdownMenu>
              <DropdownMenuTrigger
                render={
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={rows.length === 0}
                    className="gap-1.5"
                  >
                    <Download className="size-3.5" />
                    {t("events.export")}
                  </Button>
                }
              />
              <DropdownMenuContent align="end">
                <DropdownMenuItem
                  onClick={() => downloadText(serializeEventsToJson(rows), "events.json")}
                >
                  {t("events.export_json")}
                </DropdownMenuItem>
                <DropdownMenuItem
                  onClick={() => downloadText(serializeEventsToCsv(rows), "events.csv")}
                >
                  {t("events.export_csv")}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
            <Badge variant={connected && !paused ? "success" : "secondary"} className="font-mono text-micro-sm">
              <Radio className="mr-1 size-3" />
              {paused ? t("events.paused") : connected ? t("events.live") : t("events.polling")}
            </Badge>
            <Button variant="outline" size="sm" onClick={() => void refresh()} className="gap-1.5">
              <RefreshCw className="size-3.5" />
              {t("events.refresh")}
            </Button>
          </>
        }
      >
        <SearchInput
          value={query}
          onChange={setQuery}
          placeholder={t("events.search_placeholder")}
          className="min-w-[200px] flex-1"
          label={t("events.search_placeholder")}
        />
        <div className="inline-flex items-center gap-0.5 rounded-lg border border-border/70 bg-muted/45 p-0.5">
          {EVENT_TIME_WINDOWS.map((win) => (
            <Button
              key={win}
              type="button"
              size="xs"
              variant={timeWindow === win ? "secondary" : "ghost"}
              aria-pressed={timeWindow === win}
              onClick={() => setTimeWindow(win)}
              className="px-2 font-mono text-xs"
            >
              {t(WINDOW_LABEL_KEYS[win])}
            </Button>
          ))}
        </div>
        {dockAgentId && (
          <Button
            type="button"
            size="xs"
            variant={followSession ? "default" : "outline"}
            onClick={() => setFollowSession((v) => !v)}
          >
            {followSession ? t("events.follow_session") : t("events.follow_all")}
          </Button>
        )}
      </PageToolbar>

      {partialFailureLabels.length > 0 && (
        <div role="alert" className="flex flex-wrap items-center gap-3 rounded-xl border border-warning/30 bg-warning/10 px-4 py-2.5 text-xs text-warning-ink">
          <AlertTriangle className="size-4 shrink-0" aria-hidden="true" />
          <span className="min-w-0 flex-1">{t("events.partial_load_failed", { sources: partialFailureLabels.join(", ") })}</span>
        </div>
      )}

      {/* Interactive source filter chips */}
      <div className="flex flex-wrap items-center gap-2">
        <button
          type="button"
          onClick={() => setSourceFilter("all")}
          aria-pressed={sourceFilter === "all"}
          className={`flex items-center gap-1.5 rounded-lg border px-2.5 py-1 text-xs transition-colors ${
            sourceFilter === "all"
              ? "border-primary/40 bg-primary/10 font-medium text-foreground shadow-xs"
              : "border-border/70 bg-card text-muted-foreground hover:border-border hover:text-foreground"
          }`}
        >
          <span>{t("events.source_all")}</span>
          <span className="font-mono font-semibold text-foreground">{mergedRows.length}</span>
        </button>

        {EVENT_SOURCES.map((src) => {
          const Icon = src.icon;
          const failed = failedSourceIds.has(src.id);
          const active = sourceFilter === src.id;
          return (
            <button
              key={src.id}
              type="button"
              onClick={() => setSourceFilter(active ? "all" : src.id)}
              aria-pressed={active}
              className={`flex items-center gap-1.5 rounded-lg border px-2.5 py-1 text-xs transition-colors ${
                active
                  ? "border-primary/40 bg-primary/10 font-medium text-foreground shadow-xs"
                  : failed
                    ? "border-warning/40 bg-card text-muted-foreground hover:text-foreground"
                    : "border-border/70 bg-card text-muted-foreground hover:border-border hover:text-foreground"
              }`}
            >
              <span className={`flex size-5 items-center justify-center rounded-md ${src.style.iconBg} ${src.style.iconText}`}>
                <Icon className="size-3.5" />
              </span>
              <span>{t(src.labelKey)}</span>
              <span className={`font-mono font-semibold ${failed ? "text-warning-ink" : "text-foreground"}`}>
                {failed ? "?" : counts[src.id]}
              </span>
            </button>
          );
        })}

        {hasActiveFilters && (
          <Button type="button" variant="ghost" size="xs" onClick={clearFilters} className="gap-1 text-xs">
            <X className="size-3" />
            {t("events.clear_filters")}
          </Button>
        )}

        <div className="ml-auto font-mono text-xs text-muted-foreground">
          {visible.length === rows.length
            ? t("events.total_count", { count: rows.length })
            : t("events.shown_of_total", { shown: visible.length, total: rows.length })}
        </div>
      </div>

      {/* Event list */}
      <Card className="divide-y divide-border/50 overflow-hidden py-0">
        <DataState
          loading={loading}
          error={error}
          onRetry={() => void refresh()}
          empty={!loading && !error && rows.length === 0}
          emptyTitle={t("events.empty")}
          emptyMessage={t("events.empty_hint")}
          emptyAction={
            hasActiveFilters ? (
              <Button variant="outline" size="sm" onClick={clearFilters}>
                <X className="size-3.5" />
                {t("events.clear_filters")}
              </Button>
            ) : undefined
          }
        >
          <ul>
            {visible.map((ev) => {
              const src = getEventSource(ev.source);
              const Icon = src.icon;
              return (
                <li
                  key={ev.id}
                  onClick={() => setInspected(ev)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" || e.key === " ") {
                      e.preventDefault();
                      setInspected(ev);
                    }
                  }}
                  tabIndex={0}
                  role="button"
                  className={`group flex cursor-pointer items-start gap-3 border-l-2 ${src.style.border} ${src.style.bg} px-4 py-3 text-sm transition-colors outline-none hover:bg-muted/40 focus-visible:bg-muted/50 focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring/40`}
                >
                  {/* Source icon */}
                  <span className={`mt-0.5 flex size-6 shrink-0 items-center justify-center rounded-md ${src.style.iconBg} ${src.style.iconText}`}>
                    <Icon className="size-3.5" />
                  </span>

                  {/* Time */}
                  <span className="w-28 shrink-0 pt-0.5 font-mono text-xs text-muted-foreground">
                    {ev.at ? formatTime(ev.at) : "—"}
                  </span>

                  {/* Content */}
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-medium leading-snug">{ev.title}</span>
                      {ev.source === "task" && ev.kind && ev.kind !== ev.title && (
                        <Badge variant="outline" className="border-dashed px-1.5 py-0 font-mono text-[10px]">
                          {ev.kind}
                        </Badge>
                      )}
                      {ev.source === "alert" && ev.kind && (
                        <Badge
                          variant={
                            ev.kind === "critical" || ev.kind === "error"
                              ? "destructive"
                              : ev.kind === "warning"
                                ? "warning"
                                : "secondary"
                          }
                          className="px-1.5 py-0 text-[10px]"
                        >
                          {ev.kind}
                        </Badge>
                      )}
                      {ev.status && <StatusBadge status={ev.status} />}
                    </div>
                    {ev.detail && (
                      <div className="mt-0.5 truncate font-mono text-xs text-muted-foreground/85">
                        {ev.detail}
                      </div>
                    )}
                    {(ev.user || ev.ip) && (
                      <div className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-micro-sm text-muted-foreground/70">
                        {ev.user && <span>{ev.user}</span>}
                        {ev.ip && <span className="font-mono">{ev.ip}</span>}
                      </div>
                    )}
                  </div>

                  {/* Agent link */}
                  {ev.agentId && (
                    <Link
                      to={`/beacons/${ev.agentId}`}
                      onClick={(e) => e.stopPropagation()}
                      className="shrink-0 rounded-md border border-border/60 bg-muted/50 px-2 py-0.5 font-mono text-micro-sm text-primary transition-colors hover:border-primary/40 hover:bg-primary/10"
                    >
                      {ev.agentName || ev.agentId.slice(0, 8)}
                    </Link>
                  )}
                </li>
              );
            })}
          </ul>
          {hidden > 0 && (
            <div className="flex justify-center border-t border-border/60 bg-muted/20 p-3">
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => setVisibleCount((n) => n + PAGE_SIZE)}
              >
                {t("events.load_more", { count: hidden })}
              </Button>
            </div>
          )}
        </DataState>
      </Card>

      <EventDetailDialog
        t={t}
        event={inspected}
        onClose={() => setInspected(null)}
        onFilterSource={(src) => setSourceFilter(src)}
        onFilterQuery={(q) => setQuery(q)}
      />
    </div>
  );
}
