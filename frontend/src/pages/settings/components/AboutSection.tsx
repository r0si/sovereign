import { SettingsData } from "./types";
import { Card } from "@/components/ui/card";
import { CardHeaderRow } from "@/components/ui/card-header-row";
import { Button } from "@/components/ui/button";
import { API_BASE } from "@/lib/constants";
import { formatBytes } from "@/lib/utils";
import { BookOpen, Cpu, Download, RotateCw } from "lucide-react";
import { useI18n } from "@/lib/i18n";

export default function AboutSection({
  data, onCheckUpdate,
}: {
  data: SettingsData;
  onCheckUpdate: () => void;
}) {
  const { t } = useI18n();
  const stats = [
    { label: t("settings.about.version"), value: `v${data.server_version ?? "2.0.0"}` },
    { label: t("settings.about.protocol"), value: `v${data.protocol_version ?? "-"}` },
    { label: t("settings.about.uptime"), value: data.uptime ?? "-" },
    { label: t("settings.about.platform"), value: `${data.goos ?? "-"} / ${data.goarch ?? "-"}` },
    { label: t("settings.about.go_version"), value: data.go_version ?? "-" },
    { label: t("settings.about.memory_alloc"), value: data.alloc_mem ? formatBytes(data.alloc_mem) : "-" },
    {
      label: t("settings.about.implants"),
      value: t("settings.about.implants_value", { total: data.total_agents ?? 0, online: data.online_agents ?? 0 }),
    },
  ];

  return (
    <Card className="overflow-hidden">
      <CardHeaderRow icon={Cpu} tone="muted" title={t("settings.about.title")} description={t("settings.about.subtitle")} />
      <div className="p-(--card-spacing)">
        <dl className="grid grid-cols-2 gap-x-6 gap-y-3 text-sm md:grid-cols-4">
          {stats.map((stat) => (
            <div key={stat.label} className="min-w-0">
              <dt className="text-xs text-muted-foreground">{stat.label}</dt>
              <dd className="mt-0.5 truncate font-mono text-xs text-foreground">{stat.value}</dd>
            </div>
          ))}
        </dl>
        {(data.protocol_outdated_agents ?? 0) > 0 && (
          <p className="mt-3 rounded-lg border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning-ink">
            {t("settings.about.protocol_outdated", { n: data.protocol_outdated_agents ?? 0 })}{" "}
            <span className="text-muted-foreground">
              {t("settings.about.protocol_outdated_hint", { window: data.protocol_compat_window ?? 0 })}
            </span>
          </p>
        )}
        <div className="mt-4 flex flex-wrap gap-2">
          <Button onClick={onCheckUpdate} variant="outline" size="sm" className="gap-1.5 text-xs">
            <RotateCw className="size-4" />{t("settings.about.check_updates")}
          </Button>
          <Button variant="outline" size="sm" className="gap-1.5 text-xs" render={<a href={`${API_BASE}/docs/`} target="_blank" rel="noopener noreferrer" />}>
            <BookOpen className="size-4" />{t("settings.about.api_docs")}
          </Button>
          <Button variant="outline" size="sm" className="gap-1.5 text-xs" render={<a href={`${API_BASE}/docs/openapi.yaml`} target="_blank" rel="noopener noreferrer" />}>
            <Download className="size-4" />{t("settings.about.openapi_yaml")}
          </Button>
        </div>
        <p className="mt-4 text-center text-xs text-muted-foreground">
          {t("settings.about.version_label", { version: data.server_version ?? "2.0.0" })}
          <span className="block mt-1">{t("settings.about.authorized_only")}</span>
        </p>
      </div>
    </Card>
  );
}
