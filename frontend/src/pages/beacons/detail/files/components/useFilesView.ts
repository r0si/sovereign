import { useEffect, useMemo, useState } from "react";
import { classifyFile, isHiddenFile, type FileEntry } from "@/lib/agent-files/types";

export type FileSortKey = "name" | "size" | "mod_time";
export type FileTypeFilter = "all" | "dirs" | "files" | "images" | "code";

export interface FilesViewStats {
  totalDirs: number;
  totalFiles: number;
  totalSize: number;
  visibleCount: number;
  hiddenCount: number;
  selectedCount: number;
  selectedSize: number;
}

/**
 * Directory-view state for the file browser: row selection (scoped to the
 * current directory, so it resets on navigate), instant client-side filtering,
 * hidden-file toggle, summary stats, and dirs-first sorting.
 */
export function useFilesView(entries: FileEntry[], currentPath: string) {
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [sortKey, setSortKey] = useState<FileSortKey>("name");
  const [sortDir, setSortDir] = useState<1 | -1>(1);
  const [filterQuery, setFilterQuery] = useState("");
  const [typeFilter, setTypeFilter] = useState<FileTypeFilter>("all");
  const [showHidden, setShowHidden] = useState(true);

  // Selection and quick text filter refer to the current directory; drop on navigate.
  useEffect(() => {
    setSelected(new Set());
    setFilterQuery("");
  }, [currentPath]);

  const toggleSelect = (name: string) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(name)) next.delete(name);
      else next.add(name);
      return next;
    });
  };

  const toggleSort = (key: FileSortKey) => {
    if (sortKey === key) {
      setSortDir((d) => (d === 1 ? -1 : 1));
    } else {
      setSortKey(key);
      setSortDir(1);
    }
  };

  const clearFilters = () => {
    setFilterQuery("");
    setTypeFilter("all");
    setShowHidden(true);
  };

  const sortedEntries = useMemo(() => {
    const query = filterQuery.trim().toLowerCase();
    const list = entries.filter((entry) => {
      if (!showHidden && isHiddenFile(entry.name)) return false;
      if (query && !entry.name.toLowerCase().includes(query)) return false;
      switch (typeFilter) {
        case "dirs":
          return entry.is_dir;
        case "files":
          return !entry.is_dir;
        case "images":
          return !entry.is_dir && classifyFile(entry) === "image";
        case "code":
          return !entry.is_dir && classifyFile(entry) === "code";
        default:
          return true;
      }
    });
    const dir = sortDir;
    list.sort((a, b) => {
      if (a.is_dir !== b.is_dir) return a.is_dir ? -1 : 1;
      switch (sortKey) {
        case "size":
          return (a.size - b.size) * dir;
        case "mod_time":
          return (a.mod_time < b.mod_time ? -1 : a.mod_time > b.mod_time ? 1 : 0) * dir;
        default:
          return a.name.localeCompare(b.name) * dir;
      }
    });
    return list;
  }, [entries, filterQuery, typeFilter, showHidden, sortKey, sortDir]);

  const stats: FilesViewStats = useMemo(() => {
    let totalDirs = 0;
    let totalFiles = 0;
    let totalSize = 0;
    let hiddenCount = 0;
    let selectedCount = 0;
    let selectedSize = 0;
    for (const e of entries) {
      if (e.is_dir) totalDirs++;
      else {
        totalFiles++;
        totalSize += e.size || 0;
      }
      if (isHiddenFile(e.name)) hiddenCount++;
      if (selected.has(e.name)) {
        selectedCount++;
        if (!e.is_dir) selectedSize += e.size || 0;
      }
    }
    return {
      totalDirs,
      totalFiles,
      totalSize,
      visibleCount: sortedEntries.length,
      hiddenCount,
      selectedCount,
      selectedSize,
    };
  }, [entries, sortedEntries.length, selected]);

  const hasActiveFilters = filterQuery.trim().length > 0 || typeFilter !== "all" || !showHidden;
  const allSelected = sortedEntries.length > 0 && sortedEntries.every((e) => selected.has(e.name));

  return {
    selected,
    setSelected,
    sortKey,
    sortDir,
    toggleSelect,
    toggleSort,
    filterQuery,
    setFilterQuery,
    typeFilter,
    setTypeFilter,
    showHidden,
    setShowHidden,
    clearFilters,
    hasActiveFilters,
    sortedEntries,
    stats,
    allSelected,
  };
}
