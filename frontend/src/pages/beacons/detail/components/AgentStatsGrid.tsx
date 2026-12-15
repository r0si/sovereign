
import { useRef, memo } from "react";
import { Link } from "react-router-dom";
import { Card } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { CopyButton } from "@/components/ui/copy-button";
import { Spinner } from "@/components/ui/spinner";
import { timeAgo, formatTime } from "@/lib/utils";
import type { AgentDetail, AgentStatus } from "@/types/agent";
import { Calendar, Check, ChevronDown, Clipboard, Cpu, FileCode, FileText, Radio, X } from "lucide-react";
import { Collapsible, CollapsibleTrigger } from "@/components/ui/collapsible";
import { useI18n } from "@/lib/i18n";

function InfoRow({ label, value, mono, title, copyValue, copyLabel, isSelect }: { label: string; value: string; mono?: boolean; title?: string; copyValue?: string; copyLabel?: string; isSelect?: boolean }) {
  const spanRef = useRef<HTMLSpanElement>(null);
  const handleClick = () => {
    if (isSelect && spanRef.current) {
      const range = document.createRange();
      range.selectNodeContents(spanRef.current);
      const sel = window.getSelection();
      if (sel) { sel.removeAllRanges(); sel.addRange(range); }
    }
  };
  const isEmDash = value === "\u2014";
  const spanClasses = [
    "text-xs text-right",
    mono ? "font-mono" : "",
    "truncate min-w-0",
    isEmDash ? "text-muted-foreground" : "text-foreground font-medium",
    isSelect ? "cursor-pointer select-all" : "",
  ].filter(Boolean).join(" ");
  return (
    <div className="flex items-center justify-between gap-3" title={title ?? (isEmDash ? undefined : value)}>
      <span className="text-xs text-muted-foreground shrink-0">{label}</span>
      <div className="flex min-w-0 flex-1 items-center justify-end gap-1">
        {isSelect ? (
          <button type="button" onClick={handleClick} aria-label={`${label}: ${value}`} className={`${spanClasses} rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring`}>
            <span ref={spanRef}>{value}</span>
          </button>
        ) : (
          <span className={spanClasses}>{value}</span>
        )}
        {copyValue && <CopyButton text={copyValue} label={copyLabel} />}
      </div>
    </div>
  );
}

interface AgentStatsGridProps {
  agent: Partial<AgentDetail>;
  uptime?: string;
  timeSinceLastSeen?: string;
  sleepValue: number;
  jitterValue: number;
  onSleepChange: (v: number) => void;
  onJitterChange: (v: number) => void;
  onApplySleep: () => void;
  sleepSaving: boolean;
  status: AgentStatus;
  childAgents: unknown[];
  childrenExpanded: boolean;
  onToggleChildren: () => void;
  onExportJSON: () => void;
  onExportMarkdown: () => void;
  onCopyAllInfo: () => void;
  killDate?: string;
  onSetKillDate: () => void;
  onClearKillDate: () => void;
  /** Stack cards in a single column (right-rail layout) instead of 2-col. */
  rail?: boolean;
  /** Latest self-reported link quality from the agent detail response. */
  linkQuality?: {
    rtt_ms?: number; loss_ewma?: number; samples?: number; total?: number; at?: number;
  };
}

export default memo(function AgentStatsGrid({
  agent, uptime, timeSinceLastSeen,
  sleepValue, jitterValue, onSleepChange, onJitterChange,
  onApplySleep,   sleepSaving, status, childAgents, childrenExpanded,
  onToggleChildren, onExportJSON, onExportMarkdown, onCopyAllInfo,
  killDate, onSetKillDate, onClearKillDate, rail = false, linkQuality,
}: AgentStatsGridProps) {
  const agentID = agent.id || "";
  const { t } = useI18n();
  const pid = agent.pid;
  const processName = agent.process_name || "";
  const version = agent.version || "\u2014";
  const username = agent.username || "\u2014";
  const ip = agent.ip || "\u2014";
  const publicIP = agent.public_ip || "";
  const domain = agent.domain || "";
  const country = agent.country || "";
  const city = agent.city || "";
  const interval = agent.current_interval ?? 0;
  const jitter = agent.current_jitter ?? 0;
  const uptimeLabel = uptime || "\u2014";
  const lastSeen = agent.last_seen || "";
  const activeWindow = agent.active_window || "";
  const parentID = agent.parent_id || "";
  const peerCount = Number(agent.peer_count ?? 0);
  const createdAt = agent.created_at || "";

  return (
    <div className={`grid grid-cols-1 ${rail ? "gap-(--page-gap)" : "lg:grid-cols-2 gap-(--page-gap)"}`}>
      <Card className="p-(--card-spacing) gap-0 overflow-hidden">
        <div className="mb-3 flex items-center gap-1.5 text-micro-sm font-semibold uppercase tracking-wider text-muted-foreground">
          <Cpu className="size-3.5 shrink-0" />
          <span>{t("agents.stats_system")}</span>
        </div>
        <div className="space-y-2">
        <InfoRow label={t("agents.stats_agent_id")} value={agentID || "\u2014"} mono copyValue={agentID || undefined} copyLabel={t("agents.stats_agent_id")} isSelect />
        <InfoRow label={t("agents.stats_pid")} value={pid ? String(pid) : "\u2014"} mono />
        <InfoRow label={t("agents.stats_process")} value={processName || "\u2014"} mono />
        <InfoRow label={t("agents.stats_version")} value={version} mono />
        <InfoRow label={t("agents.stats_username")} value={username} />
        <InfoRow label={t("agents.stats_local_ip")} value={ip} mono copyValue={ip !== "\u2014" ? ip : undefined} copyLabel={t("agents.stats_local_ip")} />
        <InfoRow label={t("agents.stats_public_ip")} value={publicIP || "\u2014"} mono copyValue={publicIP || undefined} copyLabel={t("agents.stats_public_ip")} />
        <InfoRow label={t("agents.stats_domain")} value={domain || "\u2014"} />
        <InfoRow label={t("agents.stats_location")} value={[country, city].filter(Boolean).join(", ") || "\u2014"} />
        <InfoRow label={t("agents.stats_listener")} value={agent.listener_id ? `#${agent.listener_id}` : "\u2014"} mono />
        </div>
      </Card>
      <Card className="p-(--card-spacing) gap-0 overflow-hidden">
        <div className="mb-3 flex items-center gap-1.5 text-micro-sm font-semibold uppercase tracking-wider text-muted-foreground">
          <Radio className="size-3.5 shrink-0" />
          <span>{t("agents.stats_beacon")}</span>
        </div>
        <div className="space-y-2">
        <InfoRow label={t("agents.stats_sleep")} value={interval > 0 ? `${interval}s` : "0s"} mono />
        <InfoRow label={t("agents.stats_jitter")} value={jitter >= 0 ? `${jitter}%` : "\u2014"} mono />
        {linkQuality && (linkQuality.samples ?? 0) > 0 && (
          <>
            <InfoRow label={t("agents.stats_link_rtt")} value={`${linkQuality.rtt_ms ?? 0} ms`} mono />
            <InfoRow label={t("agents.stats_link_loss")} value={`${((linkQuality.loss_ewma ?? 0) * 100).toFixed(1)}%`} mono />
          </>
        )}
        <InfoRow label={t("agents.stats_uptime")} value={uptimeLabel} />
        <InfoRow label={t("agents.stats_last_seen")} value={lastSeen ? timeAgo(lastSeen, t) : "\u2014"} title={lastSeen ? formatTime(lastSeen) : undefined} />
        <InfoRow label={t("agents.stats_idle")} value={timeSinceLastSeen || "\u2014"} />
        <div className="pt-2.5 mt-2.5 border-t border-border">
          <div className="text-micro-sm text-muted-foreground mb-2 flex items-center justify-between">
            <span>{t("agents.stats_quick_adjust")}</span>
            {agentID && <Link to={`/beacons/${agentID}/config`} className="text-primary hover:underline">{t("agents.stats_full_config")} &rarr;</Link>}
          </div>
          <div className="flex items-center gap-2">
            <div className="relative flex-1">
              <Input type="number" value={sleepValue} onChange={(e) => onSleepChange(Number(e.target.value))} min={0} max={86400}
                className="h-7 pr-6 pl-2 text-xs font-mono" placeholder={t("agents.sleep")} aria-label={t("agents.stats_sleep_seconds")} />
              <span className="pointer-events-none absolute right-2 top-1/2 -translate-y-1/2 text-micro-sm text-muted-foreground">s</span>
            </div>
            <div className="relative w-20 shrink-0">
              <Input type="number" value={jitterValue} onChange={(e) => onJitterChange(Number(e.target.value))} min={0} max={100}
                className="h-7 pr-6 pl-2 text-xs font-mono" placeholder={t("agents.stats_jitter")} aria-label={t("agents.stats_jitter_percent")} />
              <span className="pointer-events-none absolute right-2 top-1/2 -translate-y-1/2 text-micro-sm text-muted-foreground">%</span>
            </div>
            <Button size="xs" onClick={onApplySleep} disabled={sleepSaving || status !== "online"}
              className="h-7 shrink-0 gap-1 px-2.5">
              {sleepSaving ? <Spinner size="xs" color="white" /> : <Check className="size-3.5" />} {t("agents.apply")}
            </Button>
          </div>
        </div>
        <InfoRow label={t("agents.stats_window")} value={activeWindow || "\u2014"} title={activeWindow || undefined} />
        {parentID && <InfoRow label={t("agents.stats_parent")} value={parentID.substring(0, 8) + "..."} />}
        {peerCount > 0 && <InfoRow label={t("agents.stats_peers")} value={String(peerCount)} />}
        {childAgents.length > 0 ? (<Collapsible open={childrenExpanded} onOpenChange={onToggleChildren}><div className="flex items-center justify-between gap-2"><span className="text-xs text-muted-foreground shrink-0">{t("agents.stats_children")}</span><CollapsibleTrigger><Button variant="ghost" size="xs" className="text-primary font-medium hover:underline">{childAgents.length} {t("agents.agents_count", { count: childAgents.length })} <ChevronDown className="size-2 ml-0.5" /></Button></CollapsibleTrigger></div></Collapsible>) : (!parentID && peerCount === 0 ? <InfoRow label={t("agents.stats_type")} value={t("agents.direct_c2")} /> : null)}
        <InfoRow label={t("agents.stats_created")} value={createdAt ? formatTime(createdAt) : "\u2014"} />
        <div className="pt-2 mt-2 border-t border-border">
          <div className="flex items-center justify-between gap-2">
            <span className="text-micro-sm text-muted-foreground">{t("agents.stats_kill_date")}</span>
            <div className="flex items-center gap-1.5">
              {killDate ? (
                <>
                  <span className="text-xs font-medium text-destructive-ink">{formatTime(killDate)}</span>
                  <Button variant="ghost" size="icon-xs" onClick={onClearKillDate} aria-label={t("agents.detail_clear_kill_date")} className="text-muted-foreground hover:text-foreground">
                    <X className="size-3" />
                  </Button>
                </>
              ) : (
                <Button variant="ghost" size="xs" onClick={onSetKillDate} className="text-micro-sm text-primary hover:bg-transparent gap-1">
                  <Calendar className="size-3" /> {t("agents.set")}
                </Button>
              )}
            </div>
          </div>
        </div>
        <div className="flex items-center justify-between gap-2 pt-2 mt-2 border-t border-border">
          <span className="text-micro-sm text-muted-foreground">{t("agents.stats_export")}</span>
          <div className="flex items-center gap-1">
            <Button variant="ghost" size="icon-xs" onClick={onExportJSON} aria-label={t("agents.stats_export_json")}>
              <FileCode className="size-4" />
            </Button>
            <Button variant="ghost" size="icon-xs" onClick={onExportMarkdown} aria-label={t("agents.stats_export_md")}>
              <FileText className="size-4" />
            </Button>
            <Button variant="ghost" size="icon-xs" onClick={onCopyAllInfo} aria-label={t("agents.stats_copy_all")}>
              <Clipboard className="size-4" />
            </Button>
          </div>
        </div>
      </div></Card>
    </div>
  );
})
