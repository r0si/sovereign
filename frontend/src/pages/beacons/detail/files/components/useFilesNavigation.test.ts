import { describe, it, expect, vi, beforeEach } from "vitest";
import { renderHook, act } from "@testing-library/react";
import { useFilesNavigation } from "./useFilesNavigation";

describe("useFilesNavigation", () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  it("tracks back/forward history across directory navigations", () => {
    const navigateTo = vi.fn();
    const { result, rerender } = renderHook(
      ({ path }) => useFilesNavigation("agent-1", path, navigateTo),
      { initialProps: { path: "/home" } },
    );

    expect(result.current.canGoBack).toBe(false);
    expect(result.current.canGoForward).toBe(false);

    rerender({ path: "/home/docs" });
    rerender({ path: "/home/docs/sub" });
    expect(result.current.canGoBack).toBe(true);
    expect(result.current.canGoForward).toBe(false);

    act(() => result.current.goBack());
    expect(navigateTo).toHaveBeenLastCalledWith("/home/docs");
    rerender({ path: "/home/docs" });
    expect(result.current.canGoBack).toBe(true);
    expect(result.current.canGoForward).toBe(true);

    act(() => result.current.goForward());
    expect(navigateTo).toHaveBeenLastCalledWith("/home/docs/sub");
    rerender({ path: "/home/docs/sub" });
    expect(result.current.canGoForward).toBe(false);
  });

  it("persists and removes per-agent path bookmarks", () => {
    const navigateTo = vi.fn();
    const { result, unmount } = renderHook(() =>
      useFilesNavigation("agent-42", "/var/log", navigateTo),
    );

    expect(result.current.isBookmarked).toBe(false);
    act(() => result.current.toggleBookmark("/var/log"));
    expect(result.current.isBookmarked).toBe(true);
    expect(result.current.bookmarks).toEqual(["/var/log"]);

    unmount();

    const { result: reloaded } = renderHook(() =>
      useFilesNavigation("agent-42", "/var/log", navigateTo),
    );
    expect(reloaded.current.bookmarks).toEqual(["/var/log"]);
    expect(reloaded.current.isBookmarked).toBe(true);

    act(() => reloaded.current.removeBookmark("/var/log"));
    expect(reloaded.current.bookmarks).toEqual([]);
    expect(reloaded.current.isBookmarked).toBe(false);
  });
});
