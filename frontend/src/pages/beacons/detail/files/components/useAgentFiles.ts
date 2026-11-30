
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { toast } from "sonner";
import { api, pollTask } from "@/lib/api";
import { paths } from "@/lib/api-paths";
import { useI18n } from "@/lib/i18n";
import { errorText } from "@/lib/errors";
import { useErrorToast } from "@/lib/hooks/useErrorToast";
import {
  cancelTransfer as cancelTransferApi,
  downloadTransferFile,
  listTransfers,
  pauseTransfer as pauseTransferApi,
  pullRemoteFile,
  pushLocalFile,
  type TransferSession,
} from "@/lib/agent-files/file-transfer";
import {
  isImageFile,
  joinPath,
  type FileEntry,
} from "@/lib/agent-files/types";
import { extractImmediateListing, filesLsTaskId, isFilesLsAck, parseLsListing } from "@/lib/agent-files/ls-listing";
import {
  fileReadPreview,
  fileTaskId,
  isFileTaskAck,
  looksLikeFileTaskAckJson,
  parseFindResult,
  type TransferProgress,
} from "@/lib/agent-files/file-task";

const LISTING_TTL_MS = 60_000;
const LISTING_CACHE_CAP = 50;
const PREVIEW_MAX_BYTES = 2 * 1024 * 1024;

function listingCacheKey(agentId: string, path: string) {
  return `${agentId}\u0000${path}`;
}

function storeListing(
  cache: Map<string, { entries: FileEntry[]; at: number }>,
  path: string,
  items: FileEntry[],
) {
  cache.delete(path);
  cache.set(path, { entries: items, at: Date.now() });
  while (cache.size > LISTING_CACHE_CAP) {
    const oldest = cache.keys().next();
    if (oldest.done) break;
    cache.delete(oldest.value);
  }
}

export function useAgentFiles(agentId: string) {
  const { t } = useI18n();
  const { toastError } = useErrorToast();
  const [currentPath, setCurrentPath] = useState("C:\\");
  const [currentPathInput, setCurrentPathInput] = useState("C:\\");
  const [entries, setEntries] = useState<FileEntry[]>([]);
  const [loading, setLoading] = useState(false);
  // A failed listing must not be rendered as "empty" (P2 class-3): the last
  // good entries stay visible and listError drives a persistent error card
  // with a retry until a reload succeeds.
  const [listError, setListError] = useState<string | null>(null);
  const [selectedFile, setSelectedFile] = useState<string | null>(null);
  const [uploadProgress, setUploadProgress] = useState(0);
  const [uploading, setUploading] = useState(false);
  const [transfers, setTransfers] = useState<TransferSession[]>([]);
  const [transfersError, setTransfersError] = useState<string | null>(null);
  const [transferBusyId, setTransferBusyId] = useState<number | null>(null);
  const [pullName, setPullName] = useState<string | null>(null);
  const [pullProgress, setPullProgress] = useState<TransferProgress | null>(null);
  const [previewContent, setPreviewContent] = useState("");
  const [previewIsImage, setPreviewIsImage] = useState(false);
  const [showPreview, setShowPreview] = useState(false);
  const [driveOutput, setDriveOutput] = useState("");
  const [showDrives, setShowDrives] = useState(false);
  const [findPattern, setFindPattern] = useState("");
  const [findResults, setFindResults] = useState<string[]>([]);
  const [huntDownload, setHuntDownload] = useState(false);
  const [usbOutput, setUsbOutput] = useState("");
  const [showUsb, setShowUsb] = useState(false);
  const [osType, setOsType] = useState<"windows" | "linux">("windows");
  const [osError, setOsError] = useState<string | null>(null);
  const uploadAbortRef = useRef<AbortController | null>(null);
  const lsAbortRef = useRef<AbortController | null>(null);
  // A push needs the original File to resume; keys include the agent id.
  const pushFilesRef = useRef(new Map<string, File>());
  const targetRef = useRef({ id: agentId, generation: 0 });
  if (targetRef.current.id !== agentId) {
    targetRef.current = { id: agentId, generation: targetRef.current.generation + 1 };
  }
  const isCurrentTarget = useCallback((id: string, generation: number) =>
    targetRef.current.id === id && targetRef.current.generation === generation, []);
  // Live mirror of currentPath: long polls must not rewind a navigation
  // the operator made while waiting (see deleteFile/mkdir/renameFile).
  const currentPathRef = useRef("");
  currentPathRef.current = currentPath;
  // Served listings by path: every ls costs a full beacon round-trip
  // (up to 90s), so repeat visits reuse the last fresh listing.
  // Mutations reload with { refresh: true }, which drops the entry first.
  const listingCacheRef = useRef(new Map<string, { entries: FileEntry[]; at: number }>());

  const showToast = useCallback((text: string, type: string = "info") => {
    if (type === "success") toast.success(text);
    else if (type === "error") toast.error(text);
    else toast(text);
  }, []);

  const upsertTransfer = useCallback((session: TransferSession) => {
    setTransfers((prev) => [session, ...prev.filter((s) => s.id !== session.id)]);
  }, []);

  const loadTransfers = useCallback(async () => {
    if (!agentId) return;
    const generation = targetRef.current.generation;
    if (!isCurrentTarget(agentId, generation)) return;
    try {
      // The server is authoritative after reloads: raw committed offsets only.
      const rows = await listTransfers(agentId);
      if (!isCurrentTarget(agentId, generation)) return;
      setTransfers((prev) => prev.length === 0 && rows.length === 0 ? prev : rows);
      setTransfersError(null);
    } catch (err) {
      if (!isCurrentTarget(agentId, generation)) return;
      // Keep the last known sessions; a transient list failure is not a
      // transfer failure and must not render as an empty transfer list.
      setTransfersError(errorText(t, err, () => t("common.load_failed")));
    }
  }, [agentId, isCurrentTarget, t]);
  const loadDirectory = useCallback(
    async (path: string, opts?: { refresh?: boolean }) => {
      if (!agentId) return;
      const generation = targetRef.current.generation;
      if (!isCurrentTarget(agentId, generation)) return;
      const cacheKey = listingCacheKey(agentId, path);
      if (!opts?.refresh) {
        const hit = listingCacheRef.current.get(cacheKey);
        if (hit && Date.now() - hit.at <= LISTING_TTL_MS) {
          setEntries(hit.entries);
          setCurrentPath(path);
          setCurrentPathInput(path);
          setListError(null);
          return;
        }
      }
      listingCacheRef.current.delete(cacheKey);
      lsAbortRef.current?.abort();
      const ac = new AbortController();
      lsAbortRef.current = ac;
      setLoading(true);
      try {
        const data = await api.post(paths.agents.filesLs(agentId), { path }, { signal: ac.signal });
        if (ac.signal.aborted || !isCurrentTarget(agentId, generation)) return;
        let items = extractImmediateListing(data) ?? [];
        if (isFilesLsAck(data)) {
          const taskId = filesLsTaskId(data);
          if (!taskId) throw new Error(t("agents.dock_files_waiting"));
          const st = await pollTask(agentId, taskId, { signal: ac.signal, timeoutMs: 90_000 });
          if (ac.signal.aborted || !isCurrentTarget(agentId, generation)) return;
          if (st.status === "failed") throw new Error(st.error || t("agents.files_ls_failed"));
          items = parseLsListing(st.result || "");
        }
        // Sorting lives in useFilesView; cache the raw listing as served.
        storeListing(listingCacheRef.current, cacheKey, items);
        setEntries(items);
        setListError(null);
        setCurrentPath(path);
        setCurrentPathInput(path);
      } catch (err) {
        if (ac.signal.aborted || !isCurrentTarget(agentId, generation)) return;
        // The toast and the persistent retry card must show the same text:
        // both go through the shared normalizer with the same fallback key.
        toastError(err, "agents.files_ls_failed");
        // Keep the last good listing: a failed load is shown via listError,
        // never by wiping entries into a reassuring "directory is empty" card.
        setListError(errorText(t, err, () => t("agents.files_ls_failed")));
      } finally {
        if (!ac.signal.aborted && isCurrentTarget(agentId, generation)) setLoading(false);
      }
    },
    [agentId, isCurrentTarget, toastError, t],
  );

  const detectOs = useCallback(async (): Promise<"windows" | "linux" | null> => {
    if (!agentId) return null;
    const generation = targetRef.current.generation;
    if (!isCurrentTarget(agentId, generation)) return null;
    try {
      const data = await api.get<{
        Agent?: { os?: string; OS?: string };
        agent?: { os?: string; OS?: string };
      }>(`${paths.agents.one(agentId)}/files?format=json`);
      if (!isCurrentTarget(agentId, generation)) return null;
      const agentData = data.agent || data.Agent || {};
      const os = String(agentData.os || agentData.OS || "").toLowerCase();
      if (os.includes("linux") || os.includes("darwin") || os.includes("unix")) {
        setOsType("linux");
        return "linux";
      }
      if (os.includes("win")) {
        setOsType("windows");
        return "windows";
      }
      setOsError(t("agents.files_detect_os_unknown"));
      return null;
    } catch (e) {
      if (!isCurrentTarget(agentId, generation)) return null;
      // Guessing "windows" here would send C:\ paths and Windows path semantics
      // to a Linux agent, so stay unknown and block browsing instead.
      setOsError(errorText(t, e, () => t("agents.files_detect_os_failed")));
      return null;
    }
  }, [agentId, isCurrentTarget, t]);

  useEffect(() => {
    if (!agentId) return;
    listingCacheRef.current.clear();
    pushFilesRef.current.clear();
    setEntries([]);
    setTransfers([]);
    setTransfersError(null);
    setSelectedFile(null);
    setPreviewContent("");
    setPreviewIsImage(false);
    setShowPreview(false);
    setDriveOutput("");
    setShowDrives(false);
    setFindResults([]);
    setUsbOutput("");
    setShowUsb(false);
    setListError(null);
    setCurrentPath("C:\\");
    setCurrentPathInput("C:\\");
    setOsType("windows");
    void loadTransfers();
    let cancelled = false;
    (async () => {
      setOsError(null);
      const os = await detectOs();
      if (cancelled || os === null) return;
      const initialPath = os === "linux" ? "/" : "C:\\";
      // Sync the visible path immediately: if the first ls fails (agent
      // offline), the input would otherwise keep showing "C:\" on Linux.
      setCurrentPath(initialPath);
      setCurrentPathInput(initialPath);
      void loadDirectory(initialPath);
    })();
    return () => {
      cancelled = true;
      // Aborting the in-flight upload stops the pump chain (its finally
      // drains the queue and returns without scheduling); queued items die
      // with this hook instance — no leak, no extra handling needed.
      if (uploadAbortRef.current) {
        uploadAbortRef.current.abort();
        uploadAbortRef.current = null;
      }
      if (lsAbortRef.current) {
        lsAbortRef.current.abort();
        lsAbortRef.current = null;
      }
    };
  }, [agentId, detectOs, loadDirectory, loadTransfers]);

  useEffect(() => {
    if (!transfers.some((s) => s.status === "active" || s.status === "paused")) return;
    const timer = setInterval(() => { void loadTransfers(); }, 4000);
    return () => clearInterval(timer);
  }, [transfers, loadTransfers]);

  const navigateTo = useCallback(
    (path: string) => {
      void loadDirectory(path);
      setSelectedFile(null);
    },
    [loadDirectory],
  );

  const downloadFile = useCallback(
    async (filename: string) => {
      const generation = targetRef.current.generation;
      if (!isCurrentTarget(agentId, generation)) return;
      const remote = joinPath(currentPath, filename, osType);
      const known = entries.find((e) => e.name === filename)?.size ?? 0;
      setPullName(filename);
      setPullProgress(null);
      try {
        showToast(t("agents.files_pull_queued", { filename }), "info");
        const kind = await pullRemoteFile({
          agentId,
          remotePath: remote,
          filename,
          fileSize: known,
          t,
          onProgress: (pct) => { if (isCurrentTarget(agentId, generation)) setPullProgress(pct); },
        });
        if (!isCurrentTarget(agentId, generation)) return;
        if (kind === "partial") {
          showToast(t("agents.files_pull_partial", { filename, size: String(known || "") }), "info");
        } else {
          showToast(t("agents.files_pulled", { filename }), "success");
        }
      } catch (err) {
        if (!isCurrentTarget(agentId, generation)) return;
        toastError(err, "agents.files_pull_failed");
      } finally {
        if (isCurrentTarget(agentId, generation)) {
          setPullName(null);
          setPullProgress(null);
          void loadTransfers();
        }
      }
    },
    [agentId, currentPath, entries, osType, isCurrentTarget, showToast, toastError, t, loadTransfers],
  );

  const readFile = useCallback(
    async (filename: string) => {
      const generation = targetRef.current.generation;
      if (!isCurrentTarget(agentId, generation)) return;
      const path = joinPath(currentPath, filename, osType);
      const knownSize = entries.find((e) => e.name === filename)?.size ?? 0;
      if (knownSize > PREVIEW_MAX_BYTES) {
        showToast(t("agents.files_preview_too_large"), "error");
        return;
      }
      try {
        const data = await api.post(paths.agents.filesRead(agentId), { path });
        if (!isCurrentTarget(agentId, generation)) return;
        let raw = "";
        if (isFileTaskAck(data)) {
          const taskId = fileTaskId(data);
          if (!taskId) throw new Error(t("agents.files_read_waiting"));
          showToast(t("agents.files_read_waiting"), "info");
          const st = await pollTask(agentId, taskId, { timeoutMs: 90_000 });
          if (!isCurrentTarget(agentId, generation)) return;
          if (st.status === "failed") throw new Error(st.error || t("agents.files_read_failed"));
          raw = st.result || "";
        } else {
          const rec = data as { content?: string; data?: string };
          raw = rec.content || rec.data || "";
        }
        const preview = fileReadPreview(raw, isImageFile(filename), filename);
        if (!isCurrentTarget(agentId, generation)) return;
        if (!preview.content && looksLikeFileTaskAckJson(raw)) throw new Error(t("agents.files_read_waiting"));
        setPreviewContent(preview.content);
        setPreviewIsImage(preview.isImage);
        setShowPreview(true);
        setSelectedFile(filename);
      } catch (err) {
        if (!isCurrentTarget(agentId, generation)) return;
        toastError(err, "agents.files_read_failed");
      }
    },
    [agentId, currentPath, entries, osType, isCurrentTarget, showToast, toastError, t],
  );

  const deleteFile = useCallback(
    async (filename: string) => {
      const generation = targetRef.current.generation;
      if (!isCurrentTarget(agentId, generation)) return;
      const pathAtStart = currentPathRef.current;
      const path = joinPath(pathAtStart, filename, osType);
      try {
        const data = await api.post(paths.agents.filesDelete(agentId), { path });
        if (!isCurrentTarget(agentId, generation)) return;
        if (isFileTaskAck(data)) {
          const taskId = fileTaskId(data);
          if (taskId) {
            const st = await pollTask(agentId, taskId, { timeoutMs: 90_000 });
            if (!isCurrentTarget(agentId, generation)) return;
            if (st.status === "failed") throw new Error(st.error || t("agents.files_delete_failed"));
          }
        }
        // Don't rewind a navigation the operator made while the poll was in
        // flight — the new location already loaded itself.
        if (currentPathRef.current !== pathAtStart) return;
        await loadDirectory(pathAtStart, { refresh: true });
        if (selectedFile === filename) setSelectedFile(null);
      } catch (err) {
        if (!isCurrentTarget(agentId, generation)) return;
        toastError(err, "agents.files_delete_failed");
      }
    },
    [agentId, osType, selectedFile, isCurrentTarget, loadDirectory, showToast, toastError, t],
  );

  const mkdir = useCallback(
    async (dirname: string) => {
      const generation = targetRef.current.generation;
      if (!isCurrentTarget(agentId, generation)) return;
      const name = dirname.trim().replace(/[\\/]+$/, "");
      if (!name) return;
      const pathAtStart = currentPathRef.current;
      const path = joinPath(pathAtStart, name, osType);
      try {
        const data = await api.post(paths.agents.filesMkdir(agentId), { path });
        if (!isCurrentTarget(agentId, generation)) return;
        if (isFileTaskAck(data)) {
          const taskId = fileTaskId(data);
          if (taskId) {
            const st = await pollTask(agentId, taskId, { timeoutMs: 90_000 });
            if (!isCurrentTarget(agentId, generation)) return;
            if (st.status === "failed") throw new Error(st.error || t("agents.files_mkdir_failed"));
          }
        }
        showToast(t("agents.files_mkdir_done", { name }), "success");
        if (currentPathRef.current !== pathAtStart) return;
        await loadDirectory(pathAtStart, { refresh: true });
      } catch (err) {
        if (!isCurrentTarget(agentId, generation)) return;
        toastError(err, "agents.files_mkdir_failed");
      }
    },
    [agentId, osType, isCurrentTarget, loadDirectory, showToast, toastError, t],
  );

  const renameFile = useCallback(
    async (filename: string, newName: string) => {
      const generation = targetRef.current.generation;
      if (!isCurrentTarget(agentId, generation)) return;
      const target = newName.trim().replace(/^[\\/]+/, "");
      if (!target || target === filename) return;
      const pathAtStart = currentPathRef.current;
      const src = joinPath(pathAtStart, filename, osType);
      // A bare name renames in place; a sub-path moves within the tree.
      const dst = /[\\/]/.test(target) ? target : joinPath(pathAtStart, target, osType);
      try {
        const data = await api.post(paths.agents.filesRename(agentId), { path: src, dest: dst });
        if (!isCurrentTarget(agentId, generation)) return;
        if (isFileTaskAck(data)) {
          const taskId = fileTaskId(data);
          if (taskId) {
            const st = await pollTask(agentId, taskId, { timeoutMs: 90_000 });
            if (!isCurrentTarget(agentId, generation)) return;
            if (st.status === "failed") throw new Error(st.error || t("agents.files_rename_failed"));
          }
        }
        showToast(t("agents.files_rename_done", { filename }), "success");
        if (currentPathRef.current !== pathAtStart) return;
        await loadDirectory(pathAtStart, { refresh: true });
        if (selectedFile === filename) setSelectedFile(null);
      } catch (err) {
        if (!isCurrentTarget(agentId, generation)) return;
        toastError(err, "agents.files_rename_failed");
      }
    },
    [agentId, osType, selectedFile, isCurrentTarget, loadDirectory, showToast, toastError, t],
  );

  const chmodFile = useCallback(
    async (filename: string, mode: string) => {
      const generation = targetRef.current.generation;
      if (!isCurrentTarget(agentId, generation)) return;
      const m = mode.trim();
      if (!m) return;
      const pathAtStart = currentPathRef.current;
      const path = joinPath(pathAtStart, filename, osType);
      try {
        const data = await api.post(paths.agents.filesChmod(agentId), { path, mode: m });
        if (!isCurrentTarget(agentId, generation)) return;
        if (isFileTaskAck(data)) {
          const taskId = fileTaskId(data);
          if (taskId) {
            const st = await pollTask(agentId, taskId, { timeoutMs: 90_000 });
            if (!isCurrentTarget(agentId, generation)) return;
            if (st.status === "failed") throw new Error(st.error || t("agents.files_chmod_failed"));
          }
        }
        showToast(t("agents.files_chmod_done", { filename }), "success");
        if (currentPathRef.current !== pathAtStart) return;
        await loadDirectory(pathAtStart, { refresh: true });
      } catch (err) {
        if (!isCurrentTarget(agentId, generation)) return;
        toastError(err, "agents.files_chmod_failed");
      }
    },
    [agentId, osType, isCurrentTarget, loadDirectory, showToast, toastError, t],
  );

  // Uploads run through a serial queue: concurrent pushLocalFile calls used
  // to share one abort ref + progress state, so cancel only aborted the last
  // file and progress bars overwrote each other mid-flight.
  interface QueuedUpload {
    file: File;
    dest: string;
    onDone?: () => void;
  }
  const uploadQueueRef = useRef<QueuedUpload[]>([]);
  const uploadActiveRef = useRef(false);
  // Indirection so the pump's finally can schedule the next file without a
  // self-reference inside its own initializer (TDZ).
  const pumpRef = useRef<() => void>(() => undefined);

  const pumpUploadQueue = useCallback(() => {
    const generation = targetRef.current.generation;
    if (!isCurrentTarget(agentId, generation)) return;
    if (uploadActiveRef.current) return;
    const next = uploadQueueRef.current.shift();
    if (!next) {
      setUploading(false);
      setUploadProgress(0);
      return;
    }
    uploadActiveRef.current = true;
    setUploading(true);
    setUploadProgress(0);
    const abort = new AbortController();
    uploadAbortRef.current = abort;
    const pathAtStart = currentPathRef.current;
    showToast(t("agents.files_push_queued", { name: next.file.name }), "info");
    void pushLocalFile({
      agentId,
      destPath: next.dest,
      file: next.file,
      t,
      onProgress: (pct) => { if (!abort.signal.aborted && isCurrentTarget(agentId, generation)) setUploadProgress(pct); },
      onSession: (session) => { if (!abort.signal.aborted && isCurrentTarget(agentId, generation)) upsertTransfer(session); },
      signal: abort.signal,
    })
      .then(() => {
        if (abort.signal.aborted || !isCurrentTarget(agentId, generation)) return;
        showToast(t("agents.files_push_done", { name: next.file.name }), "success");
        next.onDone?.();
        if (currentPathRef.current === pathAtStart) void loadDirectory(pathAtStart);
        void loadTransfers();
      })
      .catch((err) => {
        if (abort.signal.aborted || !isCurrentTarget(agentId, generation)) return;
        toastError(err, "agents.files_push_failed");
      })
      .finally(() => {
        uploadActiveRef.current = false;
        if (uploadAbortRef.current === abort) uploadAbortRef.current = null;
        if (abort.signal.aborted || !isCurrentTarget(agentId, generation)) {
          uploadQueueRef.current.length = 0;
          setUploading(false);
          setUploadProgress(0);
          return;
        }
        pumpRef.current();
      });
  }, [agentId, isCurrentTarget, loadDirectory, loadTransfers, showToast, toastError, t, upsertTransfer]);
  pumpRef.current = pumpUploadQueue;
  useEffect(() => () => { uploadQueueRef.current.length = 0; }, [agentId]);

  const cancelUpload = useCallback(() => {
    uploadQueueRef.current.length = 0;
    uploadAbortRef.current?.abort();
    uploadAbortRef.current = null;
    uploadActiveRef.current = false;
    setUploading(false);
    setUploadProgress(0);
  }, []);

  const runTransferAction = useCallback(
    async (id: number, action: "pause" | "resume" | "cancel" | "start-over") => {
      const generation = targetRef.current.generation;
      if (!isCurrentTarget(agentId, generation)) return;
      const session = transfers.find((s) => s.id === id);
      if (!session) return;
      setTransferBusyId(id);
      try {
        if (action === "pause") {
          const updated = await pauseTransferApi(agentId, id);
          if (!isCurrentTarget(agentId, generation)) return;
          upsertTransfer(updated);
        } else if (action === "cancel") {
          const updated = await cancelTransferApi(agentId, id);
          if (!isCurrentTarget(agentId, generation)) return;
          upsertTransfer(updated);
        } else {
          const file = session.direction === "push" ? pushFilesRef.current.get(listingCacheKey(agentId, session.remote_path)) : null;
          if (session.direction === "push" && !file) throw new Error(t("agents.files_transfer_repick"));
          if (session.direction === "pull") {
            await pullRemoteFile({
              agentId,
              remotePath: session.remote_path,
              filename: session.filename || session.remote_path,
              fileSize: session.total_size || undefined,
              t,
              transferId: action === "start-over" ? undefined : id,
              fresh: action === "start-over",
              onProgress: (pct) => { if (isCurrentTarget(agentId, generation)) setPullProgress(pct); },
            });
          } else if (file) {
            await pushLocalFile({
              agentId,
              destPath: session.remote_path,
              file,
              t,
              transferId: action === "start-over" ? undefined : id,
              fresh: action === "start-over",
              onSession: (updated) => { if (isCurrentTarget(agentId, generation)) upsertTransfer(updated); },
            });
          }
        }
        if (!isCurrentTarget(agentId, generation)) return;
        await loadTransfers();
      } catch (err) {
        if (!isCurrentTarget(agentId, generation)) return;
        toastError(err, session.direction === "push" ? "agents.files_push_failed" : "agents.files_pull_failed");
      } finally {
        if (isCurrentTarget(agentId, generation)) {
          setTransferBusyId(null);
          setPullProgress(null);
        }
      }
    },
    [agentId, isCurrentTarget, loadTransfers, t, toastError, transfers, upsertTransfer],
  );

  const pauseTransfer = useCallback((id: number) => { void runTransferAction(id, "pause"); }, [runTransferAction]);
  const resumeTransfer = useCallback((id: number) => { void runTransferAction(id, "resume"); }, [runTransferAction]);
  const cancelTransfer = useCallback((id: number) => { void runTransferAction(id, "cancel"); }, [runTransferAction]);
  const startOverTransfer = useCallback((id: number) => { void runTransferAction(id, "start-over"); }, [runTransferAction]);
  const downloadTransfer = useCallback((session: TransferSession) => {
    const generation = targetRef.current.generation;
    void downloadTransferFile(agentId, session.id, session.filename || session.remote_path)
      .catch((err) => {
        if (isCurrentTarget(agentId, generation)) toastError(err, "agents.files_pull_failed");
      });
  }, [agentId, isCurrentTarget, toastError]);

  const [batchBusy, setBatchBusy] = useState(false);
  const [batchProgress, setBatchProgress] = useState<{ done: number; total: number; current: string } | null>(null);
  const batchAbortRef = useRef<AbortController | null>(null);
  useEffect(() => {
    setBatchBusy(false);
    setBatchProgress(null);
    setPullName(null);
    setPullProgress(null);
    return () => { batchAbortRef.current?.abort(); };
  }, [agentId]);

  const cancelBatch = useCallback(() => {
    batchAbortRef.current?.abort();
  }, []);

  const deleteFiles = useCallback(
    async (filenames: string[]) => {
      if (filenames.length === 0 || batchBusy) return;
      const generation = targetRef.current.generation;
      if (!isCurrentTarget(agentId, generation)) return;
      setBatchBusy(true);
      const abort = new AbortController();
      batchAbortRef.current = abort;
      let ok = 0;
      let failed = 0;
      try {
        // Phase 1: dispatch every delete first — POSTs are fast and the
        // agent executes on its own beacon cadence anyway.
        const pending: { filename: string; taskId: number }[] = [];
        for (const filename of filenames) {
          if (abort.signal.aborted) break;
          try {
            const data = await api.post(paths.agents.filesDelete(agentId), { path: joinPath(currentPath, filename, osType) });
            if (!isCurrentTarget(agentId, generation)) return;
            if (isFileTaskAck(data)) {
              const taskId = fileTaskId(data);
              if (taskId) pending.push({ filename, taskId });
              else ok++;
            } else {
              ok++;
            }
          } catch (err) {
            if (abort.signal.aborted || !isCurrentTarget(agentId, generation)) break;
            failed++;
            showToast(`${filename}: ${errorText(t, err, () => t("agents.files_delete_failed"))}`, "error");
          }
        }
        // Phase 2: poll everything concurrently instead of serial 90s polls.
        let finished = 0;
        setBatchProgress({ done: 0, total: pending.length, current: pending[0]?.filename ?? "" });
        await Promise.all(
          pending.map(async (job) => {
            try {
              const st = await pollTask(agentId, job.taskId, { timeoutMs: 90_000, signal: abort.signal });
              if (!isCurrentTarget(agentId, generation)) return;
              if (st.status === "failed") throw new Error(st.error || t("agents.files_delete_failed"));
              ok++;
            } catch (err) {
              if (abort.signal.aborted || !isCurrentTarget(agentId, generation)) return;
              failed++;
              showToast(`${job.filename}: ${errorText(t, err, () => t("agents.files_delete_failed"))}`, "error");
            } finally {
              finished++;
              if (!abort.signal.aborted && isCurrentTarget(agentId, generation)) {
                setBatchProgress({ done: finished, total: pending.length, current: job.filename });
              }
            }
          }),
        );
        if (!isCurrentTarget(agentId, generation)) return;
        if (abort.signal.aborted) {
          showToast(t("agents.files_batch_cancelled"), "info");
        } else {
          showToast(t("agents.files_batch_deleted", { ok, failed }), failed > 0 ? "error" : "success");
        }
        await loadDirectory(currentPath, { refresh: true });
        setSelectedFile(null);
      } finally {
        if (isCurrentTarget(agentId, generation)) {
          if (batchAbortRef.current === abort) batchAbortRef.current = null;
          setBatchBusy(false);
          setBatchProgress(null);
        }
      }
    },
    [agentId, batchBusy, currentPath, osType, isCurrentTarget, loadDirectory, showToast, t],
  );

  const pullFiles = useCallback(
    async (filenames: string[]) => {
      if (filenames.length === 0 || batchBusy) return;
      const generation = targetRef.current.generation;
      if (!isCurrentTarget(agentId, generation)) return;
      const targets = filenames.filter((f) => !entries.find((e) => e.name === f)?.is_dir);
      if (targets.length === 0) {
        showToast(t("agents.files_batch_no_files"), "info");
        return;
      }
      setBatchBusy(true);
      const abort = new AbortController();
      batchAbortRef.current = abort;
      let ok = 0;
      let failed = 0;
      try {
        for (let i = 0; i < targets.length; i++) {
          if (abort.signal.aborted || !isCurrentTarget(agentId, generation)) break;
          const filename = targets[i];
          if (!isCurrentTarget(agentId, generation)) return;
          setBatchProgress({ done: i, total: targets.length, current: filename });
          setPullName(filename);
          try {
            const known = entries.find((e) => e.name === filename)?.size ?? 0;
            const kind = await pullRemoteFile({
              agentId,
              remotePath: joinPath(currentPath, filename, osType),
              filename,
              fileSize: known,
              t,
              signal: abort.signal,
              onProgress: (pct) => { if (isCurrentTarget(agentId, generation)) setPullProgress(pct); },
            });
            if (!isCurrentTarget(agentId, generation)) return;
            if (kind === "partial") {
              showToast(t("agents.files_pull_partial", { filename, size: String(known || "") }), "info");
            }
            ok++;
          } catch (err) {
            if (abort.signal.aborted || !isCurrentTarget(agentId, generation) || (err instanceof DOMException && err.name === "AbortError")) break;
            failed++;
            showToast(`${filename}: ${errorText(t, err, () => t("agents.files_pull_failed"))}`, "error");
          } finally {
            if (isCurrentTarget(agentId, generation)) setPullProgress(null);
          }
        }
        if (!isCurrentTarget(agentId, generation)) return;
        if (abort.signal.aborted) {
          showToast(t("agents.files_batch_cancelled"), "info");
        } else {
          showToast(t("agents.files_batch_pulled", { ok, failed }), failed > 0 ? "error" : "success");
        }
      } finally {
        if (isCurrentTarget(agentId, generation)) {
          if (batchAbortRef.current === abort) batchAbortRef.current = null;
          setBatchBusy(false);
          setBatchProgress(null);
          setPullName(null);
        }
      }
    },
    [agentId, batchBusy, currentPath, entries, osType, isCurrentTarget, showToast, t],
  );

  const uploadFile = useCallback(
    (file: File, onDone?: () => void) => {
      const dest = joinPath(currentPathRef.current, file.name, osType);
      pushFilesRef.current.set(listingCacheKey(agentId, dest), file);
      uploadQueueRef.current.push({ file, dest, onDone });
      setUploading(true);
      pumpUploadQueue();
    },
    [agentId, osType, pumpUploadQueue],
  );

  const loadDrives = useCallback(async () => {
    const generation = targetRef.current.generation;
    if (!isCurrentTarget(agentId, generation)) return;
    try {
      showToast(t("agents.files_drives_waiting"), "info");
      const data = await api.post(paths.agents.drives(agentId));
      if (!isCurrentTarget(agentId, generation)) return;
      const taskId = fileTaskId(data);
      if (!taskId) throw new Error(t("agents.files_drives_waiting"));
      const st = await pollTask(agentId, taskId, { timeoutMs: 90_000 });
      if (!isCurrentTarget(agentId, generation)) return;
      if (st.status === "failed") throw new Error(st.error || t("agents.files_no_drives"));
      setDriveOutput(st.result || "");
      setShowDrives(true);
    } catch (err) {
      if (!isCurrentTarget(agentId, generation)) return;
      toastError(err, "agents.files_drives_failed");
    }
  }, [agentId, isCurrentTarget, showToast, toastError, t]);

  const findFiles = useCallback(async () => {
    if (!findPattern.trim()) return;
    const generation = targetRef.current.generation;
    if (!isCurrentTarget(agentId, generation)) return;
    try {
      showToast(t("agents.files_find_queued"), "info");
      const data = await api.post(paths.agents.find(agentId), { pattern: findPattern, path: currentPath });
      if (!isCurrentTarget(agentId, generation)) return;
      const taskId = fileTaskId(data);
      if (!taskId) throw new Error(t("agents.files_find_failed"));
      const st = await pollTask(agentId, taskId, { timeoutMs: 180_000 });
      if (!isCurrentTarget(agentId, generation)) return;
      if (st.status === "failed") throw new Error(st.error || t("agents.files_find_failed"));
      const results = parseFindResult(st.result || "");
      setFindResults(results);
      showToast(t("agents.files_found_results", { n: results.length }), results.length > 0 ? "success" : "info");
    } catch (err) {
      if (!isCurrentTarget(agentId, generation)) return;
      toastError(err, "agents.files_find_failed");
    }
  }, [agentId, findPattern, currentPath, isCurrentTarget, showToast, toastError, t]);

  const huntFiles = useCallback(async () => {
    if (!findPattern.trim()) return;
    const generation = targetRef.current.generation;
    if (!isCurrentTarget(agentId, generation)) return;
    try {
      showToast(t("agents.files_find_queued"), "info");
      const data = await api.post(paths.agents.fileHunt(agentId), {
        pattern: findPattern,
        path: currentPath,
        download: huntDownload ? "1" : "0",
      });
      if (!isCurrentTarget(agentId, generation)) return;
      const taskId = fileTaskId(data);
      if (!taskId) throw new Error(t("agents.files_find_failed"));
      const st = await pollTask(agentId, taskId, { timeoutMs: 180_000 });
      if (!isCurrentTarget(agentId, generation)) return;
      if (st.status === "failed") throw new Error(st.error || t("agents.files_find_failed"));
      const results = parseFindResult(st.result || "");
      setFindResults(results);
      showToast(t("agents.files_found_results", { n: results.length }), results.length > 0 ? "success" : "info");
    } catch (err) {
      if (!isCurrentTarget(agentId, generation)) return;
      toastError(err, "agents.files_find_failed");
    }
  }, [agentId, findPattern, currentPath, huntDownload, isCurrentTarget, showToast, toastError, t]);

  const loadUsb = useCallback(async () => {
    const generation = targetRef.current.generation;
    if (!isCurrentTarget(agentId, generation)) return;
    try {
      showToast(t("agents.files_usb_waiting"), "info");
      const data = await api.post(paths.agents.usbEnum(agentId));
      if (!isCurrentTarget(agentId, generation)) return;
      const taskId = fileTaskId(data);
      if (!taskId) throw new Error(t("agents.files_usb_failed"));
      const st = await pollTask(agentId, taskId, { timeoutMs: 90_000 });
      if (!isCurrentTarget(agentId, generation)) return;
      if (st.status === "failed") throw new Error(st.error || t("agents.files_usb_failed"));
      setUsbOutput(st.result || "");
      setShowUsb(true);
    } catch (err) {
      if (!isCurrentTarget(agentId, generation)) return;
      toastError(err, "agents.files_usb_failed");
    }
  }, [agentId, isCurrentTarget, showToast, toastError, t]);

  const quickPaths = useMemo(
    () =>
      osType === "linux"
        ? [
            { label: t("agents.files_quick_home"), path: "/home" },
            { label: t("agents.files_quick_temp"), path: "/tmp" },
            { label: t("agents.files_quick_etc"), path: "/etc" },
            { label: t("agents.files_quick_var"), path: "/var" },
            { label: t("agents.files_quick_opt"), path: "/opt" },
            { label: t("agents.files_quick_root"), path: "/" },
          ]
        : [
            { label: t("agents.files_quick_home"), path: "C:\\Users" },
            { label: t("agents.files_quick_temp"), path: "C:\\Windows\\Temp" },
            { label: t("agents.files_quick_desktop"), path: "C:\\Users\\Public\\Desktop" },
            { label: t("agents.files_quick_documents"), path: "C:\\Users\\Public\\Documents" },
            { label: t("agents.files_quick_system32"), path: "C:\\Windows\\System32" },
            { label: t("agents.files_quick_programdata"), path: "C:\\ProgramData" },
          ],
    [osType, t],
  );

  return {
    currentPath,
    currentPathInput,
    setCurrentPathInput,
    entries,
    loading,
    listError,
    selectedFile,
    setSelectedFile,
    uploadProgress,
    uploading,
    pullName,
    transfers,
    transfersError,
    transferBusyId,
    loadTransfers,
    pauseTransfer,
    resumeTransfer,
    cancelTransfer,
    startOverTransfer,
    downloadTransfer,
    pullProgress,
    previewContent,
    previewIsImage,
    showPreview,
    setShowPreview,
    driveOutput,
    showDrives,
    setShowDrives,
    findPattern,
    setFindPattern,
    findResults,
    setFindResults,
    huntDownload,
    setHuntDownload,
    usbOutput,
    showUsb,
    setShowUsb,
    osType,
    osError,
    quickPaths,
    loadDirectory,
    navigateTo,
    downloadFile,
    readFile,
    deleteFile,
    deleteFiles,
    pullFiles,
    batchBusy,
    batchProgress,
    cancelBatch,
    mkdir,
    renameFile,
    chmodFile,
    uploadFile,
    cancelUpload,
    loadDrives,
    loadUsb,
    findFiles,
    huntFiles,
  };
}
