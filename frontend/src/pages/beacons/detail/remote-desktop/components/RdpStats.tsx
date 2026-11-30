import { memo } from "react";
import type { LiveStats } from "./live-quality";

type TKey = (key: string, params?: Record<string, string | number>) => string;

interface RdpStatsProps {
  t: TKey;
  stats: LiveStats | null;
}

/** Compact, non-announcing media health overlay for the live desktop. */
export default memo(function RdpStats({ t, stats }: RdpStatsProps) {
  const fps = stats ? String(Math.round(stats.fps)) : "—";
  const bitrate = stats ? `${(stats.bitrateKbps / 1000).toFixed(1)} Mbps` : "—";
  const loss = stats ? `${stats.lossPct.toFixed(1)}%` : "—";
  const rtt = stats?.rttKnown === false || !stats ? "—" : `${Math.round(stats.rttMs)} ms`;
  const resolution = stats && stats.width > 0 && stats.height > 0 ? `${stats.width}×${stats.height}` : "—";
  return (
    <dl
      role="status"
      aria-live="off"
      className="pointer-events-none absolute left-3 top-3 grid grid-cols-2 gap-x-3 gap-y-1 rounded-lg bg-black/55 px-3 py-2 text-micro-sm text-white/80 backdrop-blur-sm"
    >
      <dt>{t("agents.rdp_stats_fps")}</dt><dd>{fps}</dd>
      <dt>{t("agents.rdp_stats_bitrate")}</dt><dd>{bitrate}</dd>
      <dt>{t("agents.rdp_stats_loss")}</dt><dd>{loss}</dd>
      <dt>{t("agents.rdp_stats_rtt")}</dt><dd>{rtt}</dd>
      <dt>{t("agents.rdp_resolution")}</dt><dd>{resolution}</dd>
    </dl>
  );
});
