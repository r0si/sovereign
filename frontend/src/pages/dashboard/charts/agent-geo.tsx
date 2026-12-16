
import { withChartData } from "@/components/withChartData";
import { paths } from "@/lib/api-paths";
import { useI18n } from "@/lib/i18n";

interface GeoPoint { country?: string; count: number }
type MapPoint = { x: number; y: number };

const COUNTRY_POINTS: Record<string, MapPoint> = {
  中国: { x: 635, y: 154 }, China: { x: 635, y: 154 },
  美国: { x: 190, y: 150 }, "United States": { x: 190, y: 150 },
  加拿大: { x: 175, y: 105 }, Canada: { x: 175, y: 105 },
  英国: { x: 410, y: 112 }, "United Kingdom": { x: 410, y: 112 },
  德国: { x: 455, y: 125 }, Germany: { x: 455, y: 125 },
  法国: { x: 435, y: 145 }, France: { x: 435, y: 145 },
  日本: { x: 690, y: 150 }, Japan: { x: 690, y: 150 },
  澳大利亚: { x: 675, y: 280 }, Australia: { x: 675, y: 280 },
  巴西: { x: 295, y: 250 }, Brazil: { x: 295, y: 250 },
  印度: { x: 575, y: 195 }, India: { x: 575, y: 195 },
};

const FALLBACK_POINTS: MapPoint[] = [
  { x: 110, y: 210 }, { x: 365, y: 220 }, { x: 510, y: 180 },
  { x: 750, y: 190 }, { x: 385, y: 285 }, { x: 535, y: 285 },
];

function pointFor(country: string | undefined, index: number): MapPoint {
  return (country && COUNTRY_POINTS[country]) || FALLBACK_POINTS[index % FALLBACK_POINTS.length];
}

function GeoBody({ data }: { data: GeoPoint[] }) {
  const { t } = useI18n();
  const maxCount = Math.max(...data.map((point) => point.count), 1);

  return (
    <div className="space-y-2">
      {data.length === 0 ? (
        <p className="py-4 text-center text-xs text-muted-foreground">{t("dashboard.no_geo_data")}</p>
      ) : (
        <>
          <div className="relative overflow-hidden rounded-lg border border-border/70 bg-muted/20">
            <svg viewBox="0 0 800 360" role="img" aria-label={t("dashboard.beacon_geo")} className="block h-auto min-h-40 w-full text-muted-foreground">
              <title>{t("dashboard.beacon_geo")}</title>
              <desc>{data.map((point) => `${point.country || t("dashboard.unknown")}: ${point.count}`).join(", ")}</desc>
              <path className="fill-card stroke-border/70" d="M56 101 110 67 180 70 218 103 267 112 305 95 350 103 381 82 432 77 468 103 510 96 554 112 589 104 632 118 682 95 743 108 774 151 753 181 714 179 692 204 655 199 628 222 586 214 550 232 505 218 467 232 427 210 389 217 351 198 315 214 274 199 235 212 191 190 153 204 111 183 70 190 42 157Z" />
              <path className="fill-card stroke-border/70" d="M224 221 265 224 300 251 316 294 293 326 258 316 244 282 215 259Z" />
              <path className="fill-card stroke-border/70" d="M532 224 580 218 624 238 671 264 704 294 680 326 630 320 601 296 562 287 539 261Z" />
              <path className="fill-none stroke-border/40" strokeDasharray="3 7" d="M32 180h736M52 105h696M52 255h696M200 32v296M400 32v296M600 32v296" />
              {data.map((point, index) => {
                const position = pointFor(point.country, index);
                const radius = 4 + (point.count / maxCount) * 7;
                const label = `${point.country || t("dashboard.unknown")}: ${point.count}`;
                return (
                  <g key={`${point.country || "unknown"}-${index}`} role="img" aria-label={label}>
                    <circle cx={position.x} cy={position.y} r={radius + 5} className="fill-primary/15" />
                    <circle cx={position.x} cy={position.y} r={radius} className="fill-primary stroke-card" strokeWidth="2" />
                    <title>{label}</title>
                  </g>
                );
              })}
            </svg>
          </div>
          <div className="grid grid-cols-2 gap-x-4 gap-y-1.5 text-xs sm:grid-cols-3">
            {data.slice(0, 6).map((point) => (
              <div key={point.country || "unknown"} className="flex min-w-0 items-center gap-2">
                <span className="size-2 shrink-0 rounded-full bg-primary" aria-hidden="true" />
                <span className="min-w-0 flex-1 truncate text-foreground">{point.country || t("dashboard.unknown")}</span>
                <span className="font-mono text-micro-sm text-muted-foreground">{point.count}</span>
              </div>
            ))}
          </div>
        </>
      )}
    </div>
  );
}

export default withChartData<GeoPoint[]>(
  ({ data }) => <GeoBody data={data} />,
  paths.dashboard.agentGeo,
  (raw) => {
    const values = Array.isArray(raw)
      ? raw
      : raw && typeof raw === "object" && "data" in raw && Array.isArray(raw.data)
        ? raw.data
        : [];
    return values.flatMap((value) => {
      if (!value || typeof value !== "object") return [];
      const country = "country" in value && typeof value.country === "string" ? value.country : undefined;
      const count = "count" in value && typeof value.count === "number" ? value.count : Number("count" in value ? value.count : 0);
      return [{ country, count: Number.isFinite(count) ? count : 0 }];
    });
  },
);
