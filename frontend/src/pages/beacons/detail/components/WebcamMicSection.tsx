import { memo, useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { EmptyState } from "@/components/ui/empty-state";
import { Spinner } from "@/components/ui/spinner";
import { SafeImg } from "@/components/ui/safe-img";
import { toast } from "sonner";
import { Camera, Download, Mic, Trash2 } from "lucide-react";
import { api, pollTask } from "@/lib/api";
import { paths } from "@/lib/api-paths";
import { downloadBlob } from "@/lib/download";
import { useI18n } from "@/lib/i18n";
import { useErrorToast } from "@/lib/hooks/useErrorToast";
import { useMutation } from "@/lib/hooks/useMutation";
import { formatDateTime } from "@/lib/intl";
import { formatBytes } from "@/lib/utils";
import { base64ToBytes } from "./task-collect";
import CollectCard from "./CollectCard";

interface WebcamMicSectionProps {
  agentId: string;
  online: boolean;
}

interface Shot {
  id: number;
  b64: string;
  time: string;
  device: string;
}

interface Clip {
  b64: string;
  id: number;
  time: string;
  seconds: number;
}

async function runCapture(agentId: string, action: "webcam" | "mic", param: string): Promise<string> {
  const data = (await api.postJson(paths.toolkit.action(agentId), { action, param, shell: "" })) as {
    task_id?: number;
  };
  const taskId = data.task_id;
  if (!taskId) throw new Error("dispatch failed: no task id");
  const st = await pollTask(agentId, taskId, { timeoutMs: 180_000 });
  if (st.status === "failed") throw new Error(st.error || "capture failed");
  const task = (await api.get(paths.agents.task(agentId, String(taskId)))) as {
    result?: string;
    data?: { result?: string };
  };
  return task.result ?? task.data?.result ?? "";
}

type CaptureKind = "webcam" | "mic";

export const MEDIA_MAX_ITEMS = 12;
export const MEDIA_MAX_TOTAL_BYTES = 48 * 1024 * 1024;
export const MEDIA_WEBCAM_MAX_BYTES = 8 * 1024 * 1024;
export const MEDIA_MIC_MAX_BYTES = 40 * 1024 * 1024;

type MediaNotice =
  | { kind: "evicted"; items: number; bytes: number }
  | { kind: "too_large"; captureKind: CaptureKind; limit: number };

interface MediaGallery {
  shots: Shot[];
  clips: Clip[];
  notice: MediaNotice | null;
}

interface NewCapture {
  b64: string;
  time: string;
  device?: string;
  seconds?: number;
}

function mediaNoticeText(notice: MediaNotice, locale: string): string {
  if (notice.kind === "too_large") {
    const label = notice.captureKind === "webcam"
      ? (locale === "zh" ? "拍照" : "webcam")
      : (locale === "zh" ? "录音" : "microphone");
    return locale === "zh"
      ? `此${label}结果超过单条 ${formatBytes(notice.limit)} 上限，未保留。`
      : `This ${label} capture exceeds the ${formatBytes(notice.limit)} per-capture limit and was not retained.`;
  }
  return locale === "zh"
    ? `画廊已达保留上限，已淘汰最旧的 ${notice.items} 条证据（${formatBytes(notice.bytes)}）。`
    : `Gallery limit reached; the oldest ${notice.items} capture${notice.items === 1 ? "" : "s"} (${formatBytes(notice.bytes)}) ${notice.items === 1 ? "was" : "were"} removed.`;
}

function appendMediaCapture(previous: MediaGallery, kind: CaptureKind, id: number, capture: NewCapture): MediaGallery {
  let shots = kind === "webcam"
    ? [{ id, b64: capture.b64, time: capture.time, device: capture.device || "default" }, ...previous.shots]
    : previous.shots;
  let clips = kind === "mic"
    ? [{ id, b64: capture.b64, time: capture.time, seconds: capture.seconds || 10 }, ...previous.clips]
    : previous.clips;
  let totalBytes = shots.reduce((sum, shot) => sum + shot.b64.length, 0)
    + clips.reduce((sum, clip) => sum + clip.b64.length, 0);
  let evictedItems = 0;
  let evictedBytes = 0;

  while (shots.length + clips.length > MEDIA_MAX_ITEMS || totalBytes > MEDIA_MAX_TOTAL_BYTES) {
    const oldestShot = shots[shots.length - 1];
    const oldestClip = clips[clips.length - 1];
    if (!oldestShot && !oldestClip) break;
    const removeShot = !oldestClip || (oldestShot !== undefined && oldestShot.id < oldestClip.id);
    if (removeShot) {
      if (!oldestShot) break;
      shots = shots.slice(0, -1);
      totalBytes -= oldestShot.b64.length;
      evictedBytes += oldestShot.b64.length;
    } else {
      if (!oldestClip) break;
      clips = clips.slice(0, -1);
      totalBytes -= oldestClip.b64.length;
      evictedBytes += oldestClip.b64.length;
    }
    evictedItems += 1;
  }

  return {
    shots,
    clips,
    notice: evictedItems > 0 ? { kind: "evicted", items: evictedItems, bytes: evictedBytes } : null,
  };
}

export default memo(function WebcamMicSection({ agentId, online }: WebcamMicSectionProps) {
  const { t, locale } = useI18n();
  const { toastError } = useErrorToast();
  const [device, setDevice] = useState("");
  const [seconds, setSeconds] = useState("10");
  const [capturing, setCapturing] = useState<CaptureKind | null>(null);
  const nextMediaIdRef = useRef(0);
  const [gallery, setGallery] = useState<MediaGallery>({ shots: [], clips: [], notice: null });
  const { shots, clips, notice } = gallery;

  const { mutate: capture, reset: resetCapture } = useMutation({
    fn: (kind: CaptureKind, param: string) => runCapture(agentId, kind, param),
    onSuccess: (raw, kind, param) => {
      const b64 = raw.replace(/\s+/g, "");
      // An empty payload is a capture-side dead end, not an API failure:
      // it keeps the direct toast the sections use for local capability.
      if (!b64) {
        toast.error(t("agents.media_empty"));
        return;
      }
      const limit = kind === "webcam" ? MEDIA_WEBCAM_MAX_BYTES : MEDIA_MIC_MAX_BYTES;
      if (b64.length > limit) {
        setGallery((prev) => ({ ...prev, notice: { kind: "too_large", captureKind: kind, limit } }));
        return;
      }
      const time = formatDateTime();
      const id = ++nextMediaIdRef.current;
      setGallery((prev) => appendMediaCapture(
        prev,
        kind,
        id,
        kind === "webcam" ? { b64, time, device: param || "default" } : { b64, time, seconds: parseInt(param, 10) || 10 },
      ));
      toast.success(t("agents.media_captured"));
    },
    onError: (e) => toastError(e, "agents.media_failed"),
  });

  // Captures are per-agent evidence: a switch drops the gallery (and the
  // in-flight completion with it) rather than mixing the two implants.
  useEffect(() => {
    setCapturing(null);
    nextMediaIdRef.current = 0;
    setGallery({ shots: [], clips: [], notice: null });
    resetCapture();
  }, [agentId, resetCapture]);

  const handleWebcam = async () => {
    if (!agentId || capturing) return;
    setCapturing("webcam");
    try {
      await capture("webcam", device.trim());
    } finally {
      setCapturing(null);
    }
  };

  const handleMic = async () => {
    if (!agentId || capturing) return;
    const secs = Math.max(1, Math.min(300, parseInt(seconds, 10) || 10));
    // Duration only: the agent reads the first field as seconds, so a
    // multi-word device hint would corrupt device selection upstream.
    setCapturing("mic");
    try {
      await capture("mic", String(secs));
    } finally {
      setCapturing(null);
    }
  };

  const downloadShot = (s: Shot, i: number) => {
    downloadBlob(new Blob([base64ToBytes(s.b64)], { type: "image/jpeg" }), `webcam_${Date.now()}_${i}.jpg`);
  };

  const downloadClip = (c: Clip, i: number) => {
    downloadBlob(new Blob([base64ToBytes(c.b64)], { type: "audio/wav" }), `mic_${c.seconds}s_${Date.now()}_${i}.wav`);
  };

  const busy = capturing !== null;

  const empty = shots.length === 0 && clips.length === 0;
  const retainedBytes = shots.reduce((sum, shot) => sum + shot.b64.length, 0)
    + clips.reduce((sum, clip) => sum + clip.b64.length, 0);

  const galleryContent = (
    <div className="space-y-3">
      {!empty && (
        <p className="text-xs text-muted-foreground">
          {locale === "zh" ? "已保留" : "Retained"} {shots.length + clips.length}/{MEDIA_MAX_ITEMS}
          {" · "}{formatBytes(retainedBytes)}/{formatBytes(MEDIA_MAX_TOTAL_BYTES)}
        </p>
      )}
      {shots.length > 0 && (
              <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
                {shots.map((s, i) => (
                  <div key={s.id} className="group relative overflow-hidden rounded-lg border border-border">
                    <SafeImg
                      src={`data:image/jpeg;base64,${s.b64}`}
                      alt={`${t("agents.media_webcam")} ${s.time}`}
                      className="aspect-video w-full object-cover"
                      loading="lazy"
                    />
                    <div className="absolute inset-x-0 bottom-0 flex items-center justify-between gap-1 bg-black/60 px-1.5 py-1 opacity-0 transition-opacity group-hover:opacity-100">
                      <span className="truncate font-mono text-xs text-white">{s.time}</span>
                      <span className="flex gap-1">
                        <Button variant="ghost" size="icon-xs" className="text-white hover:bg-white/20" onClick={() => downloadShot(s, i)} aria-label={t("agents.files_download")}>
                          <Download className="size-3.5" />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon-xs"
                          className="text-white hover:bg-white/20"
                          onClick={() => setGallery((prev) => ({ ...prev, notice: null, shots: prev.shots.filter((_, j) => j !== i) }))}
                          aria-label={t("common.delete")}
                        >
                          <Trash2 className="size-3.5" />
                        </Button>
                      </span>
                    </div>
                  </div>
                ))}
              </div>
            )}
            {clips.map((c, i) => (
              <div key={c.id} className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-muted/50 px-2.5 py-2">
                <Mic className="size-4 shrink-0 text-muted-foreground" />
                <span className="font-mono text-xs text-muted-foreground">
                  {c.time} · {c.seconds}s
                </span>
                <audio controls preload="none" src={`data:audio/wav;base64,${c.b64}`} className="h-8 min-w-0 flex-1" />
                <Button variant="ghost" size="icon-xs" onClick={() => downloadClip(c, i)} aria-label={t("agents.files_download")}>
                  <Download className="size-3.5" />
                </Button>
                <Button
                  variant="ghost"
                  size="icon-xs"
                  className="text-destructive-ink"
                  onClick={() => setGallery((prev) => ({ ...prev, notice: null, clips: prev.clips.filter((_, j) => j !== i) }))}
                  aria-label={t("common.delete")}
                >
                  <Trash2 className="size-3.5" />
                </Button>
              </div>
            ))}
    </div>
  );

  return (
    <CollectCard
      title={t("agents.media_title")}
      icon={Camera}
      tone="info"
      emptyIcon={Camera}
      emptyTitle={t("agents.media_empty_title")}
      emptyHint={t("agents.media_empty_hint")}
      result={null}
      resultOverride={
        <div className="space-y-3">
          {notice && (
            <p role="status" className="text-xs text-amber-600 dark:text-amber-400">
              {mediaNoticeText(notice, locale)}
            </p>
          )}
          {empty ? (
            <EmptyState icon={Camera} title={t("agents.media_empty_title")} message={t("agents.media_empty_hint")} />
          ) : (
            galleryContent
          )}
        </div>
      }
    >
      <div className="grid grid-cols-1 gap-2 sm:grid-cols-[1fr_5rem_auto_auto]">
        <div>
          <Label className="block mb-1.5">{t("agents.media_device")}</Label>
          <Input
            value={device}
            onChange={(e) => setDevice(e.target.value)}
            placeholder={t("agents.media_device_ph")}
            className="h-8 font-mono text-xs"
          />
        </div>
        <div>
          <Label className="block mb-1.5">{t("agents.media_seconds")}</Label>
          <Input
            value={seconds}
            onChange={(e) => setSeconds(e.target.value.replace(/[^0-9]/g, "").slice(0, 3))}
            className="h-8 font-mono text-xs"
            inputMode="numeric"
          />
        </div>
        <div className="flex items-end gap-2">
          <Button size="sm" disabled={!online || busy} onClick={() => void handleWebcam()}>
            {capturing === "webcam" ? <Spinner size="xs" /> : <Camera className="size-4" />}
            {t("agents.media_webcam")}
          </Button>
          <Button size="sm" variant="outline" disabled={!online || busy} onClick={() => void handleMic()}>
            {capturing === "mic" ? <Spinner size="xs" /> : <Mic className="size-4" />}
            {t("agents.media_mic")}
          </Button>
        </div>
      </div>
      <p className="text-xs text-muted-foreground">{t("agents.media_hint")}</p>
    </CollectCard>
  );
});
