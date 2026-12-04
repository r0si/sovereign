import { memo, useState } from "react";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Permission } from "@/components/ui/permission";
import { usePermissions } from "@/lib/hooks/usePermissions";
import { Checkbox } from "@/components/ui/checkbox";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import {
  ArrowDown,
  ArrowUp,
  Check,
  Copy,
  Download,
  Eye,
  File,
  FileArchive,
  FileCode2,
  FilePenLine,
  FileText,
  FileVideo,
  Folder,
  ImageIcon,
  Lock,
  Pencil,
  SearchX,
  Trash2,
  X,
} from "lucide-react";
import { EDITOR_MAX_BYTES } from "@/lib/agent-files/file-task";
import { classifyFile, formatBytes, formatTimestamp, type FileEntry } from "@/lib/agent-files/types";
import type { FileSortKey } from "./useFilesView";

type TKey = (key: string, params?: Record<string, string | number>) => string;

interface FilesTableProps {
  t: TKey;
  sortedEntries: FileEntry[];
  selected: Set<string>;
  selectedSize?: number;
  allSelected: boolean;
  toggleSelect: (name: string) => void;
  selectAll: (on: boolean) => void;
  clearSelection: () => void;
  sortKey: FileSortKey;
  sortDir: 1 | -1;
  toggleSort: (key: FileSortKey) => void;
  selectedFile: string | null;
  batchBusy: boolean;
  pullName: string | null;
  hasActiveFilters?: boolean;
  onClearFilters?: () => void;
  onFileClick: (entry: FileEntry) => void;
  onCopyPath?: (name: string) => void;
  onEdit: (name: string) => void;
  onPreview: (name: string) => void;
  onDownload: (name: string) => void;
  onRename: (name: string) => void;
  onChmod: (name: string) => void;
  onDelete: (name: string) => void;
  onBatchPull: () => void;
  onBatchDelete: () => void;
  onCancelBatch: () => void;
  dragOver: boolean;
  onDragOver: () => void;
  onDragLeave: () => void;
  onDrop: (e: React.DragEvent) => void;
}

function renderEntryIcon(entry: FileEntry) {
  switch (classifyFile(entry)) {
    case "dir":
      return <Folder className="mx-auto size-4 text-primary" />;
    case "image":
      return <ImageIcon className="mx-auto size-4 text-info-ink" />;
    case "code":
      return <FileCode2 className="mx-auto size-4 text-success-ink" />;
    case "archive":
      return <FileArchive className="mx-auto size-4 text-warning-ink" />;
    case "document":
      return <FileText className="mx-auto size-4 text-info-ink" />;
    case "media":
      return <FileVideo className="mx-auto size-4 text-foreground/75" />;
    default:
      return <File className="mx-auto size-4 text-muted-foreground" />;
  }
}

/** Multi-select bar + sortable directory listing. */
export default memo(function FilesTable(props: FilesTableProps) {
  const {
    t, sortedEntries, selected, selectedSize = 0, allSelected, toggleSelect, selectAll, clearSelection,
    sortKey, sortDir, toggleSort, selectedFile, batchBusy, pullName,
    hasActiveFilters = false, onClearFilters,
    onFileClick, onCopyPath, onEdit, onPreview, onDownload, onRename, onChmod, onDelete,
    onBatchPull, onBatchDelete, onCancelBatch,
    dragOver, onDragOver, onDragLeave, onDrop,
  } = props;
  const { can } = usePermissions();
  const canWrite = can("files.write");
  const [copiedName, setCopiedName] = useState<string | null>(null);

  const handleRowCopy = (name: string) => {
    if (!onCopyPath) return;
    onCopyPath(name);
    setCopiedName(name);
    window.setTimeout(() => {
      setCopiedName((prev) => (prev === name ? null : prev));
    }, 1500);
  };

  const sortHead = (key: FileSortKey, labelKey: string, className?: string) => (
    <TableHead className={className}>
      <button type="button" onClick={() => toggleSort(key)} className="inline-flex items-center gap-1 hover:text-foreground">
        {t(labelKey)}
        {sortKey === key && (sortDir === 1 ? <ArrowUp className="size-3" /> : <ArrowDown className="size-3" />)}
      </button>
    </TableHead>
  );

  return (
    <Permission perms="files.read">
      <>
      {selected.size > 0 && (
        <Card className="flex flex-wrap items-center gap-2 p-(--card-spacing)">
          <span className="text-xs text-muted-foreground">
            {t("agents.files_selected", { n: selected.size })}
            {selectedSize > 0 ? ` (${formatBytes(selectedSize)})` : ""}
          </span>
          <Permission perms="files.write">
          <Button variant="secondary" size="sm" disabled={batchBusy} onClick={onBatchPull}>
            <Download className="size-4" /> {t("agents.files_pull_selected")}
          </Button>
          </Permission>
          <Permission perms="files.write">
            <Button variant="destructive" size="sm" disabled={batchBusy} onClick={onBatchDelete}>
              <Trash2 className="size-4" /> {t("agents.files_delete_selected")}
            </Button>
          </Permission>
          {batchBusy && (
            <Button variant="ghost" size="sm" onClick={onCancelBatch}>
              <X className="size-4" /> {t("common.cancel")}
            </Button>
          )}
          <Button variant="ghost" size="sm" disabled={batchBusy} onClick={clearSelection}>
            <X className="size-4" /> {t("agents.files_clear")}
          </Button>
        </Card>
      )}

      <Card
        className={`min-h-0 flex-1 overflow-hidden ${dragOver ? "ring-2 ring-primary" : ""}`}
        onDragOver={(e) => { if (canWrite) { e.preventDefault(); onDragOver(); } }}
        onDragLeave={onDragLeave}
        onDrop={(e) => { if (canWrite) onDrop(e); }}
      >
        {dragOver && (
          <div className="border-b border-dashed border-primary bg-primary/5 px-4 py-2 text-center text-xs text-primary">
            {t("agents.files_drop_hint")}
          </div>
        )}
        {sortedEntries.length === 0 && hasActiveFilters ? (
          <div className="flex flex-col items-center gap-2 py-10 text-center">
            <SearchX className="size-6 text-muted-foreground" />
            <p className="text-sm text-muted-foreground">{t("agents.files_filter_empty")}</p>
            {onClearFilters && (
              <Button variant="outline" size="sm" onClick={onClearFilters}>
                <X className="size-4" /> {t("agents.files_filter_reset")}
              </Button>
            )}
          </div>
        ) : (
        <Table>
          <TableHeader>
            <TableRow className="bg-muted/50">
              <TableHead className="w-10">
                <Checkbox
                  checked={allSelected}
                  onCheckedChange={(checked) => selectAll(checked === true)}
                  aria-label={t("agents.select_all")}
                />
              </TableHead>
              <TableHead className="w-10">{t("common.type")}</TableHead>
              {sortHead("name", "agents.files_col_name")}
              {sortHead("size", "agents.files_col_size", "w-24")}
              {sortHead("mod_time", "agents.files_col_modified", "w-40")}
              <TableHead className="w-72 text-right">{t("common.actions")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {sortedEntries.map((entry) => (
              <TableRow
                key={entry.name}
                className={`cursor-pointer ${selectedFile === entry.name ? "bg-primary/10" : ""}`}
                onClick={() => onFileClick(entry)}
              >
                <TableCell onClick={(e) => e.stopPropagation()}>
                  <Checkbox
                    checked={selected.has(entry.name)}
                    onCheckedChange={() => toggleSelect(entry.name)}
                    aria-label={entry.name}
                  />
                </TableCell>
                <TableCell className="text-center">
                  {renderEntryIcon(entry)}
                </TableCell>
                <TableCell>
                  <span className={`font-mono text-sm ${entry.is_dir ? "font-medium text-primary" : ""}`}>
                    {entry.name}
                  </span>
                </TableCell>
                <TableCell className="font-mono text-sm text-muted-foreground">
                  {entry.is_dir ? "" : formatBytes(entry.size)}
                </TableCell>
                <TableCell className="font-mono text-xs text-muted-foreground">
                  {formatTimestamp(entry.mod_time)}
                </TableCell>
                <TableCell className="text-right" onClick={(e) => e.stopPropagation()}>
                  <div className="flex items-center justify-end gap-1">
                    {!entry.is_dir && (
                      <>
                        <Permission perms="files.write">
                          {entry.size <= EDITOR_MAX_BYTES && (
                            <Button
                              variant="ghost"
                              size="sm"
                              onClick={() => onEdit(entry.name)}
                              aria-label={t("agents.files_edit")}
                            >
                              <FilePenLine className="size-4" /> {t("agents.files_edit")}
                            </Button>
                          )}
                        </Permission>
                        <Button variant="ghost" size="sm" onClick={() => onPreview(entry.name)}>
                          <Eye className="size-4" /> {t("agents.files_preview_btn")}
                        </Button>
                        <Button variant="ghost" size="sm" disabled={pullName === entry.name} onClick={() => onDownload(entry.name)}>
                          <Download className="size-4" /> {t("agents.files_pull")}
                        </Button>
                      </>
                    )}
                    {onCopyPath && (
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        onClick={() => handleRowCopy(entry.name)}
                        aria-label={t("agents.files_copy_path")}
                      >
                        {copiedName === entry.name ? (
                          <Check className="size-4 text-success-ink" />
                        ) : (
                          <Copy className="size-4" />
                        )}
                      </Button>
                    )}
                    <Permission perms="files.write">
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        onClick={() => onRename(entry.name)}
                        aria-label={t("agents.files_rename")}
                      >
                        <Pencil className="size-4" />
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        onClick={() => onChmod(entry.name)}
                        aria-label={t("agents.files_chmod")}
                      >
                        <Lock className="size-4" />
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        onClick={() => onDelete(entry.name)}
                        className="text-destructive-ink"
                        aria-label={t("common.delete")}
                      >
                        <Trash2 className="size-4" />
                      </Button>
                    </Permission>
                  </div>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
        )}
      </Card>
      </>
    </Permission>
  );
});
