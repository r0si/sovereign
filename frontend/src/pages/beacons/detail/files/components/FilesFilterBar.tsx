import { memo, type RefObject } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Eye, EyeOff, Search, X } from "lucide-react";
import { formatBytes } from "@/lib/agent-files/types";
import type { FileTypeFilter, FilesViewStats } from "./useFilesView";

type TKey = (key: string, params?: Record<string, string | number>) => string;

interface FilesFilterBarProps {
  t: TKey;
  inputRef: RefObject<HTMLInputElement | null>;
  filterQuery: string;
  setFilterQuery: (v: string) => void;
  typeFilter: FileTypeFilter;
  setTypeFilter: (v: FileTypeFilter) => void;
  showHidden: boolean;
  setShowHidden: (v: boolean) => void;
  hasActiveFilters: boolean;
  clearFilters: () => void;
  stats: FilesViewStats;
}

const TYPE_OPTIONS: { value: FileTypeFilter; labelKey: string }[] = [
  { value: "all", labelKey: "agents.files_filter_all" },
  { value: "dirs", labelKey: "agents.files_filter_dirs" },
  { value: "files", labelKey: "agents.files_filter_files" },
  { value: "images", labelKey: "agents.files_filter_images" },
  { value: "code", labelKey: "agents.files_filter_code" },
];

/** Instant directory filter bar + type filter chips + hidden-file toggle + directory stats. */
export default memo(function FilesFilterBar({
  t,
  inputRef,
  filterQuery,
  setFilterQuery,
  typeFilter,
  setTypeFilter,
  showHidden,
  setShowHidden,
  hasActiveFilters,
  clearFilters,
  stats,
}: FilesFilterBarProps) {
  const totalCount = stats.totalDirs + stats.totalFiles;

  return (
    <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-muted/30 px-3 py-2">
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative w-56 max-w-full">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            ref={inputRef}
            value={filterQuery}
            onChange={(e) => setFilterQuery(e.target.value)}
            placeholder={t("agents.files_filter_placeholder")}
            aria-label={t("agents.files_filter_placeholder")}
            className="h-8 pl-8 pr-7 text-xs"
          />
          {filterQuery && (
            <button
              type="button"
              onClick={() => setFilterQuery("")}
              aria-label={t("agents.files_clear")}
              className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
            >
              <X className="size-3.5" />
            </button>
          )}
        </div>

        <div className="inline-flex items-center gap-0.5 rounded-md border border-border/60 bg-background/60 p-0.5">
          {TYPE_OPTIONS.map((opt) => (
            <Button
              key={opt.value}
              type="button"
              size="sm"
              variant={typeFilter === opt.value ? "secondary" : "ghost"}
              aria-pressed={typeFilter === opt.value}
              onClick={() => setTypeFilter(opt.value)}
              className="h-6 px-2 text-xs"
            >
              {t(opt.labelKey)}
            </Button>
          ))}
        </div>

        <Button
          type="button"
          size="sm"
          variant={showHidden ? "ghost" : "secondary"}
          aria-pressed={!showHidden}
          onClick={() => setShowHidden(!showHidden)}
          className="h-7 gap-1 px-2 text-xs"
        >
          {showHidden ? <Eye className="size-3.5" /> : <EyeOff className="size-3.5" />}
          {t("agents.files_hidden_toggle")}
          {stats.hiddenCount > 0 && (
            <span className="font-mono text-[11px] text-muted-foreground">({stats.hiddenCount})</span>
          )}
        </Button>

        {hasActiveFilters && (
          <Button type="button" size="sm" variant="ghost" onClick={clearFilters} className="h-7 px-2 text-xs">
            <X className="size-3.5" /> {t("agents.files_filter_reset")}
          </Button>
        )}
      </div>

      <div className="flex flex-wrap items-center gap-3 font-mono text-xs text-muted-foreground">
        <span>
          {t("agents.files_stats_summary", {
            dirs: stats.totalDirs,
            files: stats.totalFiles,
            size: formatBytes(stats.totalSize),
          })}
        </span>
        {hasActiveFilters && (
          <span className="text-foreground">
            {t("agents.files_stats_filtered", { visible: stats.visibleCount, total: totalCount })}
          </span>
        )}
        {stats.selectedCount > 0 && (
          <span className="text-primary">
            {t("agents.files_stats_selected", {
              n: stats.selectedCount,
              size: formatBytes(stats.selectedSize),
            })}
          </span>
        )}
      </div>
    </div>
  );
});
