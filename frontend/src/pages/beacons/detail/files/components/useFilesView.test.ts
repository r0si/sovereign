import { describe, it, expect } from "vitest";
import { renderHook, act } from "@testing-library/react";
import { useFilesView } from "./useFilesView";
import { classifyFile, isHiddenFile, type FileEntry } from "@/lib/agent-files/types";

const entries: FileEntry[] = [
  { name: "b.txt", is_dir: false, size: 200, mod_time: "2024-01-02" },
  { name: "adir", is_dir: true, size: 0, mod_time: "2024-01-03" },
  { name: "a.txt", is_dir: false, size: 100, mod_time: "2024-01-01" },
];

const richEntries: FileEntry[] = [
  { name: "docs", is_dir: true, size: 0, mod_time: "2024-01-03" },
  { name: ".env", is_dir: false, size: 64, mod_time: "2024-01-04" },
  { name: "logo.png", is_dir: false, size: 1024, mod_time: "2024-01-05" },
  { name: "main.ts", is_dir: false, size: 512, mod_time: "2024-01-06" },
  { name: "archive.zip", is_dir: false, size: 4096, mod_time: "2024-01-07" },
];

describe("useFilesView", () => {
  it("sorts dirs first, then by name ascending by default", () => {
    const { result } = renderHook(() => useFilesView(entries, "C:\\"));
    expect(result.current.sortedEntries.map((e) => e.name)).toEqual(["adir", "a.txt", "b.txt"]);
  });

  it("toggles sort key and direction", () => {
    const { result } = renderHook(() => useFilesView(entries, "C:\\"));
    act(() => {
      result.current.toggleSort("size");
    });
    expect(result.current.sortedEntries.map((e) => e.name)).toEqual(["adir", "a.txt", "b.txt"]);
    act(() => {
      result.current.toggleSort("size");
    });
    expect(result.current.sortedEntries.map((e) => e.name)).toEqual(["adir", "b.txt", "a.txt"]);
  });

  it("toggles selection and clears it on navigate", () => {
    const { result, rerender } = renderHook(({ path }) => useFilesView(entries, path), {
      initialProps: { path: "C:\\" },
    });
    act(() => {
      result.current.toggleSelect("a.txt");
    });
    expect(result.current.selected.has("a.txt")).toBe(true);
    rerender({ path: "C:\\sub" });
    expect(result.current.selected.size).toBe(0);
  });

  it("filters by query, type, and hidden toggle, and computes stats", () => {
    const { result } = renderHook(() => useFilesView(richEntries, "/app"));
    expect(result.current.stats).toEqual({
      totalDirs: 1,
      totalFiles: 4,
      totalSize: 64 + 1024 + 512 + 4096,
      visibleCount: 5,
      hiddenCount: 1,
      selectedCount: 0,
      selectedSize: 0,
    });

    act(() => result.current.setShowHidden(false));
    expect(result.current.sortedEntries.map((e) => e.name)).not.toContain(".env");
    expect(result.current.hasActiveFilters).toBe(true);

    act(() => result.current.setTypeFilter("images"));
    expect(result.current.sortedEntries.map((e) => e.name)).toEqual(["logo.png"]);

    act(() => result.current.setTypeFilter("code"));
    expect(result.current.sortedEntries.map((e) => e.name)).toEqual(["main.ts"]);

    act(() => result.current.clearFilters());
    expect(result.current.hasActiveFilters).toBe(false);
    expect(result.current.sortedEntries).toHaveLength(5);

    act(() => result.current.setFilterQuery("LOGO"));
    expect(result.current.sortedEntries.map((e) => e.name)).toEqual(["logo.png"]);

    act(() => result.current.toggleSelect("logo.png"));
    expect(result.current.stats.selectedCount).toBe(1);
    expect(result.current.stats.selectedSize).toBe(1024);
  });

  it("classifies file kinds and detects hidden files", () => {
    expect(classifyFile({ name: "src", is_dir: true })).toBe("dir");
    expect(classifyFile({ name: "pic.webp", is_dir: false })).toBe("image");
    expect(classifyFile({ name: "config.yaml", is_dir: false })).toBe("code");
    expect(classifyFile({ name: "backup.tar.gz", is_dir: false })).toBe("archive");
    expect(classifyFile({ name: "spec.pdf", is_dir: false })).toBe("document");
    expect(classifyFile({ name: "clip.mp4", is_dir: false })).toBe("media");
    expect(classifyFile({ name: "data.bin", is_dir: false })).toBe("file");
    expect(isHiddenFile(".gitignore")).toBe(true);
    expect(isHiddenFile("README.md")).toBe(false);
  });
});
