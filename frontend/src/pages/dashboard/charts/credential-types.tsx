
import { withChartData } from "@/components/withChartData";
import { paths } from "@/lib/api-paths";
import { useI18n } from "@/lib/i18n";

function CredBody({ data }: { data: Record<string, number> }) {
  const { t } = useI18n();
  const entries = Object.entries(data || {})
    .map(([k, v]) => [k, Number(v) || 0] as [string, number])
    .sort(([, a], [, b]) => b - a);
  const maxValue = Math.max(...entries.map(([, v]) => v), 1);
  return (
    <div className="space-y-1.5">
      {entries.length === 0 ? <p className="text-xs text-muted-foreground text-center py-4">{t("dashboard.no_credential_data")}</p> : entries.slice(0, 8).map(([k, v]) => (
        <div key={k} className="flex items-center gap-2 text-xs">
          <span className="w-16 text-muted-foreground truncate text-micro-sm">{k || t("dashboard.unknown")}</span>
          <div className="flex-1 h-3 bg-secondary rounded-full overflow-hidden">
            <div className="h-full bg-chart-6 rounded-full transition-colors" style={{ width: `${maxValue > 0 ? (v / maxValue) * 100 : 0}%` }}></div>
          </div>
          <span className="font-mono text-micro-sm text-muted-foreground text-right w-6">{v}</span>
        </div>
      ))}
    </div>
  );
}

export default withChartData<Record<string, number>>(
  ({ data }) => <CredBody data={data} />,
  paths.dashboard.credentialTypes,
  (raw) => {
    const arr = Array.isArray(raw)
      ? (raw as { Name?: string; Count?: number }[])
      : (((raw as { data?: { Name?: string; Count?: number }[] })?.data) || []);
    const rec: Record<string, number> = {};
    (arr as { name?: string; count?: number }[]).forEach((x) => {
      rec[x.name || ""] = Number(x.count) || 0;
    });    return rec;
  },
);

