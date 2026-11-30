
import React, { Suspense, useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { api } from "@/lib/api";
import { paths } from "@/lib/api-paths";
import { useI18n } from "@/lib/i18n";
import { usePermissions } from "@/lib/hooks/usePermissions";
import { formatTime } from "@/lib/utils";
import { ChartCard } from "@/components/ChartCard";
import { Card } from "@/components/ui/card";
import { CardHeader } from "@/components/ui/card-header";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import { EmptyState } from "@/components/ui/empty-state";
import { StatusIndicator } from "@/components/ui/status-indicator";
import { AlertTriangle, Calendar, Cpu, Globe, Inbox, Key, ListChecks, PieChart, Route, Shield } from "lucide-react";
import type { DashboardStats } from "@/types/agent";

const LazyHeatmapGrid = React.lazy(() => import("../charts/heatmap-grid"));
const LazyOSDistChart = React.lazy(() => import("../charts/os-dist"));
const LazyTaskStatusChart = React.lazy(() => import("../charts/task-status"));
const LazyCredentialTypes = React.lazy(() => import("../charts/credential-types"));
const LazyListenerTrafficSection = React.lazy(() => import("../charts/listener-traffic"));
const LazyAgentGeo = React.lazy(() => import("../charts/agent-geo"));
const LazyAttackPath = React.lazy(() => import("../charts/attack-path"));
const LazyTaskGanttSection = React.lazy(() => import("../charts/task-gantt"));
const LazyMonitorAlertsSection = React.lazy(() => import("../charts/monitor-alerts"));

/**
 * Keep below-the-fold analytics out of the initial render and request wave.
 * A generous root margin makes scrolling feel instant while avoiding work for
 * charts the operator never opens during a short dashboard visit.
 */
function DeferredAnalyticsSection({ children }: { children: React.ReactNode }) {
  const containerRef = useRef<HTMLDivElement>(null);
  const [visible, setVisible] = useState(false);

  useEffect(() => {
    const node = containerRef.current;
    if (!node || visible) return;
    if (!("IntersectionObserver" in window)) {
      setVisible(true);
      return;
    }

    const observer = new IntersectionObserver(
      ([entry]) => {
        if (entry?.isIntersecting) {
          setVisible(true);
          observer.disconnect();
        }
      },
      { rootMargin: "320px 0px" },
    );
    observer.observe(node);
    return () => observer.disconnect();
  }, [visible]);

  return (
    <div ref={containerRef} className="min-h-48" aria-busy={!visible}>
      {visible ? children : <Skeleton className="h-48 w-full rounded-lg" />}
    </div>
  );
}

function AuditStrip() {
  const { t } = useI18n();
  const [logs, setLogs] = useState<{ action?: string; username?: string; created_at?: string; details?: string }[]>([]);
  useEffect(() => {
    const controller = new AbortController();
    api.get<{ logs?: { action?: string; username?: string; created_at?: string; details?: string }[] }>(paths.audit.logs("page=1&pageSize=6"), { signal: controller.signal })
      .then((d) => setLogs(d.logs || []))
      .catch(() => setLogs([]));
    return () => controller.abort();
  }, []);
  if (logs.length === 0) return null;
  return (
    <Card className="gap-0 overflow-hidden py-0 mb-4">
      <CardHeader
        icon={Shield}
        title={t("dashboard.recent_audit")}
        action={
          <Link to="/audit" className="text-xs text-primary hover:underline">{t("dashboard.view_all")}</Link>
        }
      />
      <div className="divide-y divide-border">
        {logs.map((log, i) => (
          <div key={i} className="flex items-center justify-between px-5 py-2.5 text-xs">
            <div className="flex items-center gap-2 min-w-0">
              <Badge variant="secondary" className="text-micro-sm font-mono shrink-0">{log.action || "-"}</Badge>
              <span className="text-foreground truncate">{log.details || log.username || ""}</span>
            </div>
            <span className="text-muted-foreground shrink-0 ml-2">
              {log.created_at ? formatTime(log.created_at) : ""}
            </span>
          </div>
        ))}
      </div>
    </Card>
  );
}

export function DashboardRecentTasks({ stats }: { stats: DashboardStats | null }) {
  const { t } = useI18n();
  const recent = stats?.recent_tasks ?? [];
  const redacted = stats?.tasks_redacted === true;

  return (
    <Card className="gap-0 overflow-hidden py-0">
      <CardHeader
        icon={ListChecks}
        title={t("dashboard.recent_tasks")}
        count={redacted ? stats?.total_tasks : undefined}
        description={redacted ? t("dashboard.tasks_redacted") : undefined}
      />
      <div className="divide-y divide-border">
        {stats === null ? (
          <div className="p-(--card-spacing) space-y-2">
            {[1, 2, 3, 4].map((i) => (
              <Skeleton key={i} className="h-10 w-full" />
            ))}
          </div>
        ) : recent.length === 0 ? (
          <div className="p-(--card-spacing) text-center text-muted-foreground text-sm">
            <EmptyState icon={Inbox} title={t("dashboard.no_tasks")} />
          </div>
        ) : recent.slice(0, 10).map((task) => (
          <div key={task.id} className="flex items-center justify-between px-5 py-3 hover:bg-secondary transition-colors">
            <div className="flex items-center gap-3">
              <StatusIndicator
                status={task.status === "completed" ? "completed" : task.status === "failed" ? "failed" : task.status === "pending" ? "pending" : task.status === "cancelled" ? "cancelled" : "running"}
                variant="dotOnly"
                size="sm"
                ariaLabel={task.status}
              />
              <span className="text-micro-sm text-muted-foreground w-16 shrink-0">
                {task.status === "completed" ? t("tasks.completed") : task.status === "failed" ? t("tasks.failed") : task.status === "pending" ? t("tasks.pending") : task.status === "cancelled" ? t("tasks.cancelled") : t("tasks.running")}
              </span>
              {redacted ? (
                <span className="text-xs font-mono text-foreground">#{task.id}</span>
              ) : (
                <>
                  <span className="text-xs font-mono text-foreground">{task.type}</span>
                  <span className="text-xs text-muted-foreground truncate max-w-xs">{task.command}</span>
                </>
              )}
            </div>
            <div className="flex items-center gap-2 text-xs text-muted-foreground">
              <time dateTime={task.created_at}>{task.created_at ? formatTime(task.created_at) : ""}</time>
              {redacted && task.updated_at && task.updated_at !== task.created_at && (
                <time dateTime={task.updated_at} title={task.updated_at}>{formatTime(task.updated_at)}</time>
              )}
            </div>
          </div>
        ))}
      </div>
    </Card>
  );
}

export default function AnalyticsView({
  range,
  stats,
}: {
  range: string;
  stats: DashboardStats | null;
}) {
  const { t } = useI18n();
  const { can } = usePermissions();
  const canViewTasks = can("tasks.read");
  const canViewCreds = can("credentials.read");

  return (
    <div>
      <AuditStrip />

      <Suspense fallback={<Skeleton className="h-64 w-full rounded-md" />}>
        <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-4 gap-5 mb-5">
          {canViewTasks && <ChartCard title={t("dashboard.heatmap")} icon={Calendar} iconColor="emerald" exportFilename="activity-heatmap.png"><LazyHeatmapGrid range={range} /></ChartCard>}
          <ChartCard title={t("dashboard.os_dist")} icon={Cpu} iconColor="info" exportFilename="os-distribution.png"><LazyOSDistChart /></ChartCard>
          {canViewTasks && <ChartCard title={t("dashboard.task_status")} icon={PieChart} iconColor="warning" exportFilename="task-status.png"><LazyTaskStatusChart /></ChartCard>}
          {canViewCreds && <ChartCard title={t("dashboard.cred_types")} icon={Key} iconColor="violet" exportFilename="credential-types.png"><LazyCredentialTypes /></ChartCard>}
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-5 mb-7">
          <DeferredAnalyticsSection><LazyListenerTrafficSection range={range} className="animate-fade-slide-up" /></DeferredAnalyticsSection>
          <DeferredAnalyticsSection><ChartCard title={t("dashboard.beacon_geo")} icon={Globe} iconColor="rose" exportFilename="agent-geo.png"><LazyAgentGeo /></ChartCard></DeferredAnalyticsSection>
          <DeferredAnalyticsSection><ChartCard title={t("dashboard.attack_path")} icon={Route} iconColor="warning" exportFilename="attack-path.png"><LazyAttackPath /></ChartCard></DeferredAnalyticsSection>
        </div>

        <div className="grid grid-cols-1 lg:grid-cols-2 gap-5 mb-7">
          {canViewTasks && <DeferredAnalyticsSection><LazyTaskGanttSection range={range} /></DeferredAnalyticsSection>}
          <DeferredAnalyticsSection><ChartCard title={t("dashboard.active_alerts")} icon={AlertTriangle} iconColor="warning"><LazyMonitorAlertsSection /></ChartCard></DeferredAnalyticsSection>
        </div>
      </Suspense>

      <DashboardRecentTasks stats={stats} />
    </div>
  );
}
