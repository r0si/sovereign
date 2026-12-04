import { memo, useMemo, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import {
  ArrowLeft,
  ArrowRight,
  Check,
  ChevronLeft,
  ChevronRight,
  Copy,
  FolderOpen,
  Star,
  X,
} from "lucide-react";
import { parentPath } from "@/lib/agent-files/types";

type TKey = (key: string, params?: Record<string, string | number>) => string;

interface FilesPathBarProps {
  t: TKey;
  osType: "linux" | "windows";
  currentPath: string;
  currentPathInput: string;
  setCurrentPathInput: (v: string) => void;
  navigateTo: (path: string) => void;
  quickPaths: { label: string; path: string }[];
  canGoBack?: boolean;
  canGoForward?: boolean;
  onGoBack?: () => void;
  onGoForward?: () => void;
  bookmarks?: string[];
  isBookmarked?: boolean;
  onToggleBookmark?: (path: string) => void;
  onRemoveBookmark?: (path: string) => void;
}

/** Path input + history Back/Forward + bookmark & copy + breadcrumb trail + quick-jump buttons. */
export default memo(function FilesPathBar({
  t,
  osType,
  currentPath,
  currentPathInput,
  setCurrentPathInput,
  navigateTo,
  quickPaths,
  canGoBack = false,
  canGoForward = false,
  onGoBack,
  onGoForward,
  bookmarks = [],
  isBookmarked = false,
  onToggleBookmark,
  onRemoveBookmark,
}: FilesPathBarProps) {
  const [copied, setCopied] = useState(false);
  const sep = osType === "linux" ? "/" : "\\";
  // Derive root from current path instead of hardcoding "C:\\" — browsing
  // D:\foo roots at D:\, and drive-root slices resolve to "C:\\" not "C:".
  const { rootPath, pathParts } = useMemo(() => {
    const driveMatch = currentPath.match(/^([A-Za-z]:)/);
    const root = osType === "linux" ? "/" : (driveMatch ? driveMatch[1] + "\\" : "C:\\");
    return { rootPath: root, pathParts: currentPath.split(/[\\/]/).filter(Boolean) };
  }, [currentPath, osType]);

  const goUp = () => navigateTo(parentPath(currentPath, osType));

  const handleCopyPath = async () => {
    if (!currentPath) return;
    try {
      await navigator.clipboard?.writeText(currentPath);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      // Clipboard API may be unavailable in non-HTTPS or test environments.
    }
  };

  const handleBreadcrumbClick = (index: number) => {
    const parts = currentPath.split(/[\\/]/).filter(Boolean);
    if (index === 0) {
      navigateTo(rootPath);
    } else {
      const sliced = parts.slice(0, index);
      const joined = sliced.join(sep);
      const needsSlash = osType !== "linux" && sliced.length === 1 && !joined.endsWith("\\");
      navigateTo(osType === "linux" ? "/" + joined : (needsSlash ? joined + "\\" : joined));
    }
  };

  return (
    <div className="rounded-lg border border-border bg-muted/40 p-4">
      <div className="mb-3 flex flex-wrap items-center gap-2">
        {onGoBack && onGoForward && (
          <div className="inline-flex items-center gap-0.5">
            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    type="button"
                    variant="outline"
                    size="icon-sm"
                    disabled={!canGoBack}
                    onClick={onGoBack}
                    aria-label={t("agents.files_back")}
                  >
                    <ChevronLeft className="size-4" />
                  </Button>
                }
              />
              <TooltipContent>{t("agents.files_back")} (Alt+←)</TooltipContent>
            </Tooltip>
            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    type="button"
                    variant="outline"
                    size="icon-sm"
                    disabled={!canGoForward}
                    onClick={onGoForward}
                    aria-label={t("agents.files_forward")}
                  >
                    <ChevronRight className="size-4" />
                  </Button>
                }
              />
              <TooltipContent>{t("agents.files_forward")} (Alt+→)</TooltipContent>
            </Tooltip>
          </div>
        )}
        <FolderOpen className="size-4 shrink-0 text-muted-foreground" />
        <Input
          value={currentPathInput}
          onChange={(e) => setCurrentPathInput(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") navigateTo(currentPathInput);
          }}
          className="min-w-40 flex-1 font-mono"
          aria-label={t("agents.dock_files_path")}
        />
        <Button onClick={() => navigateTo(currentPathInput)}>
          <ArrowRight className="size-4" /> {t("agents.files_go")}
        </Button>
        <Button variant="secondary" onClick={goUp} aria-label={t("agents.files.go_up")}>
          <ArrowLeft className="size-4" /> {t("agents.files_up")}
        </Button>
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                type="button"
                variant="outline"
                size="icon-sm"
                onClick={() => void handleCopyPath()}
                aria-label={t("agents.files_copy_path")}
              >
                {copied ? <Check className="size-4 text-success-ink" /> : <Copy className="size-4" />}
              </Button>
            }
          />
          <TooltipContent>{copied ? t("agents.files_copied") : t("agents.files_copy_path")}</TooltipContent>
        </Tooltip>
        {onToggleBookmark && (
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  type="button"
                  variant="outline"
                  size="icon-sm"
                  onClick={() => onToggleBookmark(currentPath)}
                  aria-label={isBookmarked ? t("agents.files_bookmark_remove") : t("agents.files_bookmark_add")}
                  aria-pressed={isBookmarked}
                >
                  <Star className={`size-4 ${isBookmarked ? "fill-warning text-warning-ink" : ""}`} />
                </Button>
              }
            />
            <TooltipContent>
              {isBookmarked ? t("agents.files_bookmark_remove") : t("agents.files_bookmark_add")}
            </TooltipContent>
          </Tooltip>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-1 text-sm">
        <Button
          variant="ghost"
          size="sm"
          onClick={() => navigateTo(rootPath)}
          className={`font-mono ${currentPath === rootPath ? "bg-primary/10 text-foreground" : "text-primary"}`}
        >
          {rootPath}
        </Button>
        {pathParts.map((part, i) => (
          <span key={`${part}-${i}`} className="flex items-center gap-1">
            <span className="font-mono text-muted-foreground">{sep}</span>
            <Button
              variant="ghost"
              size="sm"
              onClick={() => handleBreadcrumbClick(i + 1)}
              className={`font-mono ${i === pathParts.length - 1 ? "bg-primary/10 text-foreground" : "text-primary"}`}
            >
              {part}
            </Button>
          </span>
        ))}
      </div>
      <div className="mt-3 flex flex-wrap items-center gap-2 text-xs">
        <span className="font-medium text-muted-foreground">{t("agents.files_quick")}</span>
        {quickPaths.map((qp) => (
          <Button key={qp.path} variant="outline" size="sm" onClick={() => navigateTo(qp.path)}>
            {qp.label}
          </Button>
        ))}
      </div>
      {bookmarks.length > 0 && (
        <div className="mt-2 flex flex-wrap items-center gap-2 text-xs">
          <span className="inline-flex items-center gap-1 font-medium text-muted-foreground">
            <Star className="size-3 text-warning-ink" />
            {t("agents.files_bookmarks")}
          </span>
          {bookmarks.map((bm) => (
            <span
              key={bm}
              className="inline-flex items-center rounded-md border border-border bg-background/80 pl-2 pr-1 text-xs"
            >
              <button
                type="button"
                onClick={() => navigateTo(bm)}
                className="max-w-52 truncate py-1 font-mono hover:text-primary"
                title={bm}
              >
                {bm}
              </button>
              {onRemoveBookmark && (
                <button
                  type="button"
                  onClick={() => onRemoveBookmark(bm)}
                  aria-label={`${t("agents.files_bookmark_remove")} ${bm}`}
                  className="ml-1 rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
                >
                  <X className="size-3" />
                </button>
              )}
            </span>
          ))}
        </div>
      )}
    </div>
  );
});
