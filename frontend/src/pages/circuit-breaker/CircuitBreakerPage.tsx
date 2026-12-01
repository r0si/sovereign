
import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import { paths } from "@/lib/api-paths";
import { useApiResource } from "@/lib/hooks/useApiResource";
import { POLL } from "@/lib/polling";
import { EmptyState } from "@/components/ui/empty-state";
import { PageContainer } from "@/components/ui/page-container";
import { PageSpinner } from "@/components/ui/spinner";
import { DataError } from "@/components/ui/data-state";
import { StatCard } from "@/components/ui/animated-stat-card";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { toast } from "sonner";
import { formatTime, isZeroTime } from "@/lib/utils";
import { SectionCard } from "@/components/ui/section-card";
import { Banner } from "@/components/ui/banner";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter } from "@/components/ui/dialog";
import { Activity, AlertCircle, AlertTriangle, ArrowLeftRight, ArrowRight, Gauge, History, MoreHorizontal, Radio, RotateCw, ShieldCheck, SlidersHorizontal } from "lucide-react";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { Popover, PopoverTrigger, PopoverContent } from "@/components/ui/popover";
import { useI18n } from "@/lib/i18n";

interface ListenerDetail {
  target: string;
  scheme: string;
  host: string;
  port: number;
  status: string;
  consecutive_fails: number;
  last_probe: string;
  fail_reasons: string[];
}

interface BreakerConfig {
  failure_threshold: number;
  cooldown_seconds: number;
  half_open_max_reqs: number;
  health_check_seconds: number;
}

interface BreakerEvent {
  id: number;
  listener_id: string;
  old_state: string;
  new_state: string;
  reason: string;
  created_at: string;
}

export default function CircuitBreakerPage({ embedded = false }: { embedded?: boolean } = {}) {
  const { t } = useI18n();
  const [config, setConfig] = useState<BreakerConfig>({
    failure_threshold: 3,
    cooldown_seconds: 300,
    half_open_max_reqs: 3,
    health_check_seconds: 60,
  });
  const [showConfigModal, setShowConfigModal] = useState(false);
  const [configForm, setConfigForm] = useState<BreakerConfig>(config);

  const { data, loading, error, refresh } = useApiResource<{
    listeners: ListenerDetail[];
    config?: Partial<BreakerConfig>;
    events: BreakerEvent[];
  }>({
    fetcher: async () => {
      const [detData, cfgData, evtData] = await Promise.all([
        api.get<{ listeners?: ListenerDetail[] }>(paths.circuitBreaker.detail),
        api.get<{ failure_threshold?: number; cooldown_seconds?: number; half_open_max_reqs?: number; health_check_seconds?: number }>(paths.circuitBreaker.config),
        api.get<{ events?: BreakerEvent[] }>(paths.circuitBreaker.events),
      ]);
      return {
        // Go encodes an empty slice as null; a null `fail_reasons` makes the
        // `l.fail_reasons.length` reads below throw and blanks the whole page.
        // An unprobed listener carries Go's zero time, which formats as year 1.
        listeners: (detData.listeners || []).map((l) => ({
          ...l,
          fail_reasons: l.fail_reasons ?? [],
          last_probe: isZeroTime(l.last_probe) ? "" : l.last_probe,
        })) as ListenerDetail[],
        config: cfgData as Partial<BreakerConfig>,
        events: (evtData.events || []) as BreakerEvent[],
      };
    },
    pollMs: POLL.circuitBreaker,
    toastThrottleMs: POLL.toastThrottle,
    errorMessage: t("cb.load_failed"),
  });
  const listeners = data?.listeners ?? [];
  const events = data?.events ?? [];
  // Thresholds are prefilled from the server; until they load, the form holds
  // placeholders that would reset the real breaker configuration on save.
  const configLoaded = data?.config?.failure_threshold !== undefined;

  useEffect(() => {
    const cfg = data?.config;
    if (cfg?.failure_threshold !== undefined) {
      setConfig(cfg as BreakerConfig);
      setConfigForm(cfg as BreakerConfig);
    }
  }, [data]);

  const handleSaveConfig = async () => {
    if (!configLoaded) {
      toast.error(t("cb.config_unread"));
      return;
    }
    try {
      await api.postJson(paths.circuitBreaker.config, configForm);
      setConfig(configForm);
      setShowConfigModal(false);
      toast.success(t("cb.config_saved"));
    } catch { toast.error(t("cb.config_save_failed")); }
  };

  const handleReset = async (listenerId: string) => {
    try {
      await api.post(paths.circuitBreaker.reset(listenerId));
      toast.success(t("cb.listener_reset", { id: listenerId }));
      refresh();
    } catch { toast.error(t("cb.reset_failed")); }
  };

  const handleToggle = async (listenerId: string, state: string) => {
    try {
      await api.postJson(paths.circuitBreaker.toggle(listenerId), { state });
      toast.success(t("cb.listener_toggled", { id: listenerId, state }));
      refresh();
    } catch { toast.error(t("cb.toggle_failed")); }
  };

  const healthyCount = listeners.filter(l => l.status === "healthy").length;
  const burnedCount = listeners.filter(l => l.status === "burned").length;
  const unstableCount = listeners.filter(l => l.status === "unstable").length;

  if (loading) return embedded ? <PageSpinner /> : <PageContainer title={t("cb.title")} subtitle={t("cb.subtitle")}><PageSpinner /></PageContainer>;

  if (error) {
    return embedded ? (
      <DataError message={error} onRetry={refresh} />
    ) : (
      <PageContainer title={t("cb.title")} subtitle={t("cb.subtitle")}>
        <DataError message={error} onRetry={refresh} />
      </PageContainer>
    );
  }

  const statusBadges = (
    <div className="flex items-center gap-3">
      <StatusIndicator status="healthy" variant="dot" label={`${healthyCount} ${t("cb.closed")}`} />
      {unstableCount > 0 && (
        <StatusIndicator status="unstable" variant="dot" label={`${unstableCount} ${t("cb.half_open")}`} />
      )}
      {burnedCount > 0 && (
        <StatusIndicator status="burned" variant="dot" label={`${burnedCount} ${t("cb.open")}`} pulse />
      )}
    </div>
  );

  const body = (
    <>
      {embedded && <div className="flex items-center justify-end">{statusBadges}</div>}
        <Banner tone="warning" className="items-start">
          <div className="font-semibold">{t("cb.honesty_title")}</div>
          <div className="text-xs text-muted-foreground mt-0.5">{t("cb.honesty_desc")}</div>
        </Banner>

        <div className="grid grid-cols-2 sm:grid-cols-4 gap-4 sm:gap-5">
          <StatCard label={t("cb.closed")} value={healthyCount} color="emerald" icon={<ShieldCheck className="size-4" />} sub={t("cb.closed_desc")} />
          <StatCard label={t("cb.half_open")} value={unstableCount} color="amber" icon={<AlertTriangle className="size-4" />} sub={t("cb.half_open_desc")} />
          <StatCard label={t("cb.open")} value={burnedCount} color="destructive" icon={<Radio className="size-4" />} sub={t("cb.open_desc")} />
          <StatCard label={t("cb.check_interval")} value={`${config.health_check_seconds}s`} color="indigo" icon={<Gauge className="size-4" />} sub={t("cb.probes_every", { seconds: config.health_check_seconds })} />
        </div>

        <SectionCard
          title={t("cb.monitored_listeners")}
          icon={Activity}
          tone="info"
          action={
            <Button variant="ghost" size="sm" onClick={() => { setConfigForm(config); setShowConfigModal(true); }}>
              <SlidersHorizontal className="size-4" />{t("cb.config")}
            </Button>
          }
        >
          <div className="p-(--card-spacing)">
            <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="max-sm:hidden">ID</TableHead>
                <TableHead>{t("cb.col_target")}</TableHead>
                <TableHead>{t("cb.col_status")}</TableHead>
                <TableHead className="max-sm:hidden">{t("cb.col_fails")}</TableHead>
                <TableHead className="max-sm:hidden">{t("cb.col_last_probe")}</TableHead>
                <TableHead className="sticky-end text-right">{t("cb.col_controls")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {listeners.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={6} className="px-4 py-10 text-center text-xs text-muted-foreground"><EmptyState icon={Activity} title={t("cb.empty_listeners")} /></TableCell>
                </TableRow>
              ) : listeners.map((l) => {
                const idStr = l.target;
                return (
                  <TableRow key={idStr} className="hover:bg-muted transition-colors">
                    <TableCell className="max-sm:hidden px-4 py-3">
                      <code className="font-semibold text-foreground">{idStr}</code>
                    </TableCell>
                    <TableCell className="px-4 py-3">
                      <span className="text-muted-foreground">{l.scheme}://{l.host}:{l.port}</span>
                    </TableCell>
                    <TableCell className="px-4 py-3">
                      <StatusIndicator
                        status={l.status === "healthy" ? "healthy" : l.status === "unstable" ? "unstable" : l.status === "burned" ? "burned" : "unknown"}
                        variant="dot"
                        label={l.status === "healthy" ? t("cb.closed") : l.status === "unstable" ? t("cb.half_open") : l.status === "burned" ? t("cb.open") : t("cb.unknown")}
                        pulse={l.status === "burned"}
                      />
                    </TableCell>
                    <TableCell className="max-sm:hidden px-4 py-3">
                      <span className={`text-xs font-medium ${l.consecutive_fails >= 3 ? "text-destructive-ink" : l.consecutive_fails > 0 ? "text-warning-ink" : "text-muted-foreground"}`}>
                        {l.consecutive_fails}
                      </span>
                    </TableCell>
                    <TableCell className="max-sm:hidden px-4 py-3 text-xs text-muted-foreground">
                      {l.last_probe ? formatTime(l.last_probe) : t("cb.never")}
                    </TableCell>
                    <TableCell className="sticky-end px-4 py-3 text-right">
                      <div className="flex items-center justify-end gap-1">
                        <Tooltip>
                          <TooltipTrigger render={<Button variant="ghost" size="icon-sm" onClick={() => handleReset(idStr)} aria-label={t("circuit_breaker.reset_healthy")} />}>
                            <RotateCw className="size-4" />
                          </TooltipTrigger>
                          <TooltipContent>{t("circuit_breaker.reset_healthy")}</TooltipContent>
                        </Tooltip>
                        <Popover>
                          <PopoverTrigger render={<Button variant="ghost" size="icon-sm" aria-label={t("circuit_breaker.force_state")} />}>
                            <MoreHorizontal className="size-4" />
                          </PopoverTrigger>
                          <PopoverContent align="end" sideOffset={4} className="w-[120px] p-1">
                            <Button variant="ghost" size="xs" onClick={() => handleToggle(idStr, "closed")} className="w-full justify-start text-xs">
                              <StatusIndicator status="healthy" variant="dotOnly" size="sm" ariaLabel={t("cb.closed")} className="mr-2" />{t("cb.closed")}
                            </Button>
                            <Button variant="ghost" size="xs" onClick={() => handleToggle(idStr, "half-open")} className="w-full justify-start text-xs">
                              <StatusIndicator status="unstable" variant="dotOnly" size="sm" ariaLabel={t("cb.half_open")} className="mr-2" />{t("cb.half_open")}
                            </Button>
                            <Button variant="ghost" size="xs" onClick={() => handleToggle(idStr, "open")} className="w-full justify-start text-xs">
                              <StatusIndicator status="burned" variant="dotOnly" size="sm" ariaLabel={t("cb.open")} className="mr-2" />{t("cb.open")}
                            </Button>
                          </PopoverContent>
                        </Popover>
                      </div>
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
          </div>
        </SectionCard>

        {/* Fail Reasons */}
        {listeners.some(l => (l.fail_reasons?.length ?? 0) > 0) && (
          <SectionCard
            title={t("cb.recent_failures")}
            icon={AlertCircle}
            tone="destructive"
            headerAccent
          >
            <div className="space-y-2 max-h-48 overflow-y-auto p-(--card-spacing)">
              {listeners.filter(l => (l.fail_reasons?.length ?? 0) > 0).map(l => (
              (l.fail_reasons ?? []).map((reason, idx) => (
                <div key={`${l.target}-${idx}`} className="flex items-start gap-2 p-3 bg-muted border border-border rounded-lg">
                  <AlertCircle className="size-4" />
                  <div className="min-w-0">
                    <code className="text-xs font-semibold text-foreground">{l.target}</code>
                    <p className="text-xs text-muted-foreground">{reason}</p>
                  </div>
                </div>
              ))))}
            </div>
          </SectionCard>
        )}

        <SectionCard
          title={t("cb.state_history")}
          icon={History}
          tone="muted"
          headerAccent
        >
          <div className="p-(--card-spacing)">
          {events.length === 0 ? (
            <p className="text-xs text-muted-foreground text-center py-6">{t("cb.no_events")}</p>
          ) : (
            <div className="space-y-2 max-h-64 overflow-y-auto">
              {events.map((e) => (
                <div key={e.id} className="flex items-start gap-3 p-3 bg-muted border border-border rounded-lg">
                  <ArrowLeftRight className="size-4" />
                  <div className="flex-1 min-w-0">
                    <div className="flex items-center gap-2 text-xs">
                      <code className="font-semibold text-foreground">{e.listener_id}</code>
                      <span className="text-muted-foreground">{e.old_state}</span>
                      <ArrowRight className="size-4" />
                      <StatusIndicator
                        status={e.new_state === "healthy" ? "healthy" : e.new_state === "open" || e.new_state === "burned" ? "burned" : "unstable"}
                        variant="dot"
                        size="sm"
                        label={e.new_state}
                      />
                      {e.reason && <span className="text-muted-foreground">({e.reason})</span>}
                    </div>
                    <p className="text-micro-sm text-muted-foreground mt-0.5">{formatTime(e.created_at)}</p>
                  </div>
                </div>
              ))}
             </div>
          )}
          </div>
        </SectionCard>
    </>
  );

  return (
    <>
      {embedded ? (
        <div className="space-y-6">{body}</div>
      ) : (
        <PageContainer title={t("cb.title")} subtitle={t("cb.subtitle")} actions={statusBadges}>
          {body}
        </PageContainer>
      )}

      <Dialog open={showConfigModal} onOpenChange={setShowConfigModal}>
        <DialogContent size="md">
          <DialogHeader>
            <DialogTitle>{t("cb.config_title")}</DialogTitle>
          </DialogHeader>
          <div className="space-y-4">
            {!configLoaded && (
              <p role="alert" className="rounded-lg border border-destructive/25 bg-destructive/10 p-3 text-xs text-destructive-ink">
                {t("cb.config_unread")}
              </p>
            )}
            <fieldset disabled={!configLoaded} className="space-y-4">
            <div>
              <Label htmlFor="cb-failure-threshold">{t("cb.failure_threshold")}</Label>
              <Input id="cb-failure-threshold" name="input-0" type="number" className="mt-1" value={configForm.failure_threshold} onChange={(e) => setConfigForm({ ...configForm, failure_threshold: parseInt(e.target.value) || 3 })} min={1} />
              <p className="text-micro-sm text-muted-foreground mt-1">{t("cb.failure_threshold_desc")}</p>
            </div>
            <div>
              <Label htmlFor="cb-cooldown">{t("cb.cooldown")}</Label>
              <Input id="cb-cooldown" name="input-1" type="number" className="mt-1" value={configForm.cooldown_seconds} onChange={(e) => setConfigForm({ ...configForm, cooldown_seconds: parseInt(e.target.value) || 300 })} min={10} />
              <p className="text-micro-sm text-muted-foreground mt-1">{t("cb.cooldown_desc")}</p>
            </div>
            <div>
              <Label htmlFor="cb-half-open-max">{t("cb.half_open_max")}</Label>
              <Input id="cb-half-open-max" name="input-2" type="number" className="mt-1" value={configForm.half_open_max_reqs} onChange={(e) => setConfigForm({ ...configForm, half_open_max_reqs: parseInt(e.target.value) || 3 })} min={1} />
              <p className="text-micro-sm text-muted-foreground mt-1">{t("cb.half_open_max_desc")}</p>
            </div>
            <div>
              <Label htmlFor="cb-health-check-interval">{t("cb.health_check_interval")}</Label>
              <Input id="cb-health-check-interval" name="input-3" type="number" className="mt-1" value={configForm.health_check_seconds} onChange={(e) => setConfigForm({ ...configForm, health_check_seconds: parseInt(e.target.value) || 60 })} min={5} />
              <p className="text-micro-sm text-muted-foreground mt-1">{t("cb.health_check_desc")}</p>
            </div>
            </fieldset>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setShowConfigModal(false)}>{t("common.cancel")}</Button>
            <Button onClick={handleSaveConfig} disabled={!configLoaded}>{t("cb.save_config")}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
