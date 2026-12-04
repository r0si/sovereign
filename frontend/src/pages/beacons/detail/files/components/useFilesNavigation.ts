import { useCallback, useEffect, useRef, useState } from "react";

const STORAGE_PREFIX = "sovereign:file-bookmarks:";
const MAX_HISTORY = 50;

function readBookmarks(agentId: string): string[] {
  if (!agentId) return [];
  try {
    const raw = window.localStorage.getItem(STORAGE_PREFIX + agentId);
    if (!raw) return [];
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.filter((v): v is string => typeof v === "string" && v.trim().length > 0);
  } catch {
    return [];
  }
}

function writeBookmarks(agentId: string, list: string[]) {
  if (!agentId) return;
  try {
    window.localStorage.setItem(STORAGE_PREFIX + agentId, JSON.stringify(list));
  } catch {
    // Ignore storage quota / private mode errors.
  }
}

/**
 * Tracks browser-style Back/Forward directory history and per-agent path
 * bookmarks (persisted in localStorage) on top of useAgentFiles's navigateTo.
 */
export function useFilesNavigation(
  agentId: string,
  currentPath: string,
  navigateTo: (path: string) => void,
) {
  const [history, setHistory] = useState<string[]>(() => (currentPath ? [currentPath] : []));
  const [historyIndex, setHistoryIndex] = useState<number>(() => (currentPath ? 0 : -1));
  const [bookmarks, setBookmarks] = useState<string[]>(() => readBookmarks(agentId));
  const navigatingHistoryRef = useRef(false);

  // Reload bookmarks when switching agents.
  useEffect(() => {
    setBookmarks(readBookmarks(agentId));
  }, [agentId]);

  // Record every non-history path change into the history stack.
  useEffect(() => {
    if (!currentPath) return;
    if (navigatingHistoryRef.current) {
      navigatingHistoryRef.current = false;
      return;
    }
    setHistory((prev) => {
      const current = prev[historyIndex];
      if (current === currentPath) return prev;
      const truncated = historyIndex >= 0 ? prev.slice(0, historyIndex + 1) : [];
      const next = [...truncated, currentPath].slice(-MAX_HISTORY);
      setHistoryIndex(next.length - 1);
      return next;
    });
    // Intentionally omit historyIndex from deps so index updates don't re-push.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [currentPath]);

  const canGoBack = historyIndex > 0;
  const canGoForward = historyIndex >= 0 && historyIndex < history.length - 1;

  const goBack = useCallback(() => {
    if (historyIndex <= 0) return;
    const nextIdx = historyIndex - 1;
    const target = history[nextIdx];
    if (!target) return;
    navigatingHistoryRef.current = true;
    setHistoryIndex(nextIdx);
    navigateTo(target);
  }, [history, historyIndex, navigateTo]);

  const goForward = useCallback(() => {
    if (historyIndex < 0 || historyIndex >= history.length - 1) return;
    const nextIdx = historyIndex + 1;
    const target = history[nextIdx];
    if (!target) return;
    navigatingHistoryRef.current = true;
    setHistoryIndex(nextIdx);
    navigateTo(target);
  }, [history, historyIndex, navigateTo]);

  const isBookmarked = Boolean(currentPath) && bookmarks.includes(currentPath);

  const toggleBookmark = useCallback(
    (path: string) => {
      if (!path) return;
      setBookmarks((prev) => {
        const next = prev.includes(path) ? prev.filter((p) => p !== path) : [...prev, path];
        writeBookmarks(agentId, next);
        return next;
      });
    },
    [agentId],
  );

  const removeBookmark = useCallback(
    (path: string) => {
      setBookmarks((prev) => {
        const next = prev.filter((p) => p !== path);
        writeBookmarks(agentId, next);
        return next;
      });
    },
    [agentId],
  );

  return {
    canGoBack,
    canGoForward,
    goBack,
    goForward,
    bookmarks,
    isBookmarked,
    toggleBookmark,
    removeBookmark,
  };
}
