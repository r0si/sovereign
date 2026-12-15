
import { memo } from "react";
import { Card } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Link } from "react-router-dom";
import { CopyButton } from "@/components/ui/copy-button";
import { MetaChip } from "@/components/ui/meta-chip";
import { StatusBadge } from "@/components/ui/status-indicator";
import type { AgentDetail, AgentStatus } from "@/types/agent";
import { Activity, Apple, Bot, Crown, FolderOpen, Key, Link as LinkIcon, MapPin, Monitor, MoreHorizontal, PictureInPicture2, Radio, RefreshCw, ScrollText, Shield, Skull, SlidersHorizontal, Terminal, Trash2 } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { DropdownMenu, DropdownMenuTrigger, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator } from "@/components/ui/dropdown-menu";
import { useI18n } from "@/lib/i18n";
import { usePermissions } from "@/lib/hooks/usePermissions";
import { isExperimentalDesktop, type SessionActionQuality } from "./session-quality";
import { knownImplantVersion } from "@/lib/implant-version";
import { rebuildPayloadHref } from "@/lib/generate-query";

function QualityMark({ quality }: { quality: SessionActionQuality }) {
  const { t } = useI18n();
  if (quality === "core") return <>{t("generate.quality_core")}</>;
  if (quality === "hardened") return <>{t("generate.quality_hardened")}</>;
  if (quality === "experimental") return <>{t("generate.quality_experimental")}</>;
  return <>{t("cred.quality_scripted")}</>;
}

function getOSIcon(os: string): React.ReactNode {
  const cls = "size-6 text-primary";
  switch (os.toLowerCase()) {
    case "windows": return <Monitor className={cls} />;
    case "linux": return <Terminal className={cls} />;
    case "darwin": case "macos": return <Apple className={cls} />;
    default: return <Monitor className={cls} />;
  }
}

const STATUS_BAR_CLASS: Record<AgentStatus, string> = {
  online: "bg-success",
  stale: "bg-warning",
  offline: "bg-muted-foreground/30",
};

interface AgentHeaderProps {
  agent: Partial<AgentDetail>;
  agentId: string;
  status: AgentStatus;
  onQuickAction: (action: string, label: string) => void;
  avProducts?: string[];
  avStatus?: "unknown" | "empty" | "products";
  onKill: () => void;
  onUninstall: () => void;
  onMigrate?: () => void;
  onPopOut?: () => void;
}

export default memo(function AgentHeader({
  agent, agentId, status,
  onQuickAction, avProducts = [], avStatus = "unknown", onKill, onUninstall, onMigrate, onPopOut,
}: AgentHeaderProps) {
  const { t } = useI18n();
  const { can, permissions } = usePermissions();
  const canReadFiles = permissions == null || can("files.read");
  const hostname = agent.hostname || "\u2014";
  const ip = agent.ip || "\u2014";
  const publicIP = agent.public_ip || "";
  const os = agent.os || "\u2014";
  const arch = agent.arch || "\u2014";
  const username = agent.username || "\u2014";
  const integrity = agent.integrity || "";
  const elevated = Boolean(agent.elevated);
  const domain = agent.domain || "";
  const country = agent.country || "";
  const city = agent.city || "";
  const version = knownImplantVersion(agent.version);

  return (
    <Card className="overflow-hidden border-border/70 bg-card/90 shadow-sm">
      <div className={`h-0.5 w-full ${STATUS_BAR_CLASS[status] ?? "bg-border"}`} />
      <div className="p-(--card-spacing)">
        <div className="flex flex-col gap-4 xl:flex-row xl:items-start xl:justify-between">
          <div className="flex min-w-0 flex-1 items-start gap-3.5">
            <div className="flex size-12 shrink-0 select-none items-center justify-center rounded-xl bg-primary/10 ring-1 ring-primary/15">
              {getOSIcon(os)}
            </div>
            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center gap-2">
                <h1 className="truncate text-page-title font-bold text-foreground">{hostname}</h1>
                <StatusBadge status={status} pulse={status === "online"} />
                {integrity && (
                  <Badge variant={integrity.toLowerCase() === "system" || integrity.toLowerCase() === "high" ? "destructive" : integrity.toLowerCase() === "medium" ? "secondary" : "outline"} className="text-micro-sm uppercase">
                    {integrity}
                  </Badge>
                )}
                {elevated && (
                  <Badge variant="warning" className="text-micro-sm">
                    <Crown className="size-3.5" />
                    {t("agents.header_elevated")}
                  </Badge>
                )}
                {version ? (
                  <Badge variant="outline" className="font-mono text-micro-sm">{version}</Badge>
                ) : (
                  <Badge variant="warning" className="text-micro-sm" title={t("agents.version_unknown_hint")} render={<Link to={rebuildPayloadHref(agent)} />}>
                    {t("agents.version_unknown")}
                  </Badge>
                )}
              </div>
              <div className="mt-2.5 flex flex-wrap gap-1.5 text-xs text-muted-foreground">
                <MetaChip label={t("agents.col_ip")} valueClass="font-mono">
                  {ip}<CopyButton text={ip} label={t("agents.col_ip")} />
                </MetaChip>
                {publicIP && (
                  <MetaChip label={t("agents.header_wan")} valueClass="font-mono">
                    {publicIP}<CopyButton text={publicIP} label={t("agents.stats_public_ip")} />
                  </MetaChip>
                )}
                <MetaChip label={t("agents.header_user")}>{username}</MetaChip>
                <MetaChip label={t("agents.col_os")}>{os} {arch}</MetaChip>
                {domain && <MetaChip label={t("agents.header_domain")}>{domain}</MetaChip>}
                {country && (
                  <MetaChip label={t("agents.stats_location")} icon={<MapPin className="size-3 text-muted-foreground" />}>
                    {[country, city].filter(Boolean).join(", ")}
                  </MetaChip>
                )}
                {avProducts.length > 0 ? (
                  <MetaChip label="AV" tone="success" icon={<Shield className="size-3 text-success-ink" />}>
                    {avProducts.join(", ")}
                  </MetaChip>
                ) : status === "online" && avStatus === "empty" ? (
                  <MetaChip label="AV" icon={<Shield className="size-3 text-muted-foreground" />} valueClass="text-muted-foreground">
                    {t("hostinfo.no_security_products")}
                  </MetaChip>
                ) : status === "online" ? (
                  <MetaChip label="AV" tone="warning" icon={<Shield className="size-3 text-warning-ink" />} valueClass="text-warning-ink">
                    {t("hostinfo.av_status_unknown")}
                  </MetaChip>
                ) : null}
              </div>
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2 xl:max-w-md xl:shrink-0 xl:justify-end">
            <Button variant="default" size="sm" render={<Link to={`/beacons/${agentId}/shell`} />}>
              <Terminal className="size-4" />
              {t("nav.beacon_shell_title")}
              <kbd className="ml-0.5 text-micro-sm opacity-70">S</kbd>
            </Button>
            {canReadFiles && (
              <Button variant="outline" size="sm" render={<Link to={`/beacons/${agentId}/files`} />}>
                <FolderOpen className="size-4" />
                {t("agents.files_title")}
                <kbd className="ml-0.5 text-micro-sm opacity-50">F</kbd>
              </Button>
            )}
            <Button variant="outline" size="sm" render={<Link to={`/beacons/${agentId}/screen`} />}>
              <Monitor className="size-4" />
              {t("nav.beacon_screen")}
              <span className="text-micro opacity-70"><QualityMark quality="hardened" /></span>
              <kbd className="ml-0.5 text-micro-sm opacity-50">D</kbd>
            </Button>
            <Button variant="outline" size="sm" render={<Link to={`/ai?agent=${encodeURIComponent(agentId)}`} />}>
              <Bot className="size-4" />
              {t("ai.open_for_agent")}
            </Button>
            <DropdownMenu>
              <DropdownMenuTrigger render={<Button variant="secondary" size="sm" className="gap-1.5"><MoreHorizontal className="size-4" /> {t("agents.header_more")}</Button>} />
              <DropdownMenuContent className="w-52">
                <DropdownMenuItem onClick={onPopOut}>
                  <PictureInPicture2 className="size-4" /> {t("agents.popout_console")}
                </DropdownMenuItem>
                <DropdownMenuItem render={<Link to={rebuildPayloadHref(agent)} />}>
                  <RefreshCw className="size-4" /> {t("agents.rebuild_payload")}
                </DropdownMenuItem>
                <DropdownMenuItem render={<Link to={`/beacons/${agentId}/token`} />}>
                  <Key className="size-4" /> {t("nav.beacon_token")}
                  <span className="ml-auto text-micro text-muted-foreground"><QualityMark quality="hardened" /></span>
                </DropdownMenuItem>
                <DropdownMenuItem render={<Link to={`/beacons/${agentId}/persistence`} />}>
                  <LinkIcon className="size-4" /> {t("nav.beacon_persistence")}
                  <span className="ml-auto text-micro text-muted-foreground"><QualityMark quality="hardened" /></span>
                </DropdownMenuItem>
                <DropdownMenuItem render={<Link to={`/beacons/${agentId}/remote-desktop`} />}>
                  <Monitor className="size-4" /> {t("nav.beacon_rdp")}
                  {isExperimentalDesktop("remote-desktop") ? (
                    <span className="ml-auto text-micro text-warning-ink"><QualityMark quality="experimental" /></span>
                  ) : null}
                </DropdownMenuItem>
                {can("agents.write") && (
                  <DropdownMenuItem onClick={() => onQuickAction("beacon_now", t("agents.beacon_now"))}>
                    <Radio className="size-4" /> {t("agents.beacon_now")}
                  </DropdownMenuItem>
                )}
                <DropdownMenuItem render={<Link to={`/beacons/${agentId}/config`} />}><SlidersHorizontal className="size-4" /> {t("agents.config_hot_config")}</DropdownMenuItem>
                <DropdownMenuItem render={<Link to={`/beacons/${agentId}/traffic`} />}><Activity className="size-4" /> {t("agents.traffic_title")}</DropdownMenuItem>
                {can("audit.read") && (
                  <DropdownMenuItem render={<Link to={`/audit?tab=operations&agent_id=${encodeURIComponent(agentId)}`} />}>
                    <ScrollText className="size-4" /> {t("agents.header_operations")}
                  </DropdownMenuItem>
                )}
                {onMigrate && can("agents.write") && (
                  <DropdownMenuItem onClick={onMigrate}><RefreshCw className="size-4" /> {t("agents.header_migrate")}</DropdownMenuItem>
                )}
                <DropdownMenuSeparator />
                {can("agents.write") && (
                  <>
                    <DropdownMenuItem variant="destructive" onClick={onKill}><Skull className="size-4" /> {t("agents.kill_agent")}</DropdownMenuItem>
                    <DropdownMenuItem variant="destructive" onClick={onUninstall}><Trash2 className="size-4" /> {t("agents.uninstall")}</DropdownMenuItem>
                  </>
                )}
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        </div>
      </div>
    </Card>
  );
})
