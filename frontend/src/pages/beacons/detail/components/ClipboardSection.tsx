import { memo, useCallback, useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { EmptyState } from "@/components/ui/empty-state";
import { Spinner } from "@/components/ui/spinner";
import { CopyButton } from "@/components/ui/copy-button";
import { Switch } from "@/components/ui/switch";
import { Clipboard, ClipboardPaste, Send } from "lucide-react";
import { paths } from "@/lib/api-paths";
import { useI18n } from "@/lib/i18n";
import { formatDateTime } from "@/lib/intl";
import CollectCard from "./CollectCard";
import { useCollectTask } from "./useCollectTask";
import { collectTaskResult } from "./task-collect";

interface ClipboardSectionProps {
  agentId: string;
  online: boolean;
}

interface ClipEntry {
  text: string;
  time: string;
}

const HISTORY_CAP = 20;
// Live reads are agent tasks, so idle polling backs off: 4s after a change,
// then 8/16/20s while the buffer stays identical. A hidden tab does not poll.
const LIVE_BASE_MS = 4_000;
const LIVE_MAX_MS = 20_000;
const LIVE_TIMEOUT_MS = 20_000;

export default memo(function ClipboardSection({ agentId, online }: ClipboardSectionProps) {
  const { t } = useI18n();
  const { busy, collect, fire } = useCollectTask(agentId);
  const [draft, setDraft] = useState("");
  const [history, setHistory] = useState<ClipEntry[]>([]);
  const [current, setCurrent] = useState<ClipEntry | null>(null);
  const [live, setLive] = useState(true);
  const agentRef = useRef(agentId);
  agentRef.current = agentId;
  // A manual get and the live tick must not dispatch two clipboard tasks at
  // once; the live loop skips its turn while the shared hook is busy.
  const manualBusyRef = useRef(false);
  manualBusyRef.current = busy !== null;

  // The clipboard buffer is per-agent: drop the draft, the live value and the
  // history when the operator switches (the old entries never belonged to the
  // new agent).
  useEffect(() => {
    setDraft("");
    setHistory([]);
    setCurrent(null);
  }, [agentId]);

  // Record a value once: the current panel always shows the latest read, the
  // history keeps only distinct consecutive values instead of one row per poll.
  const remember = useCallback((text: string) => {
    const time = formatDateTime();
    setCurrent((prev) => (prev && prev.text === text ? prev : { text, time }));
    setHistory((prev) =>
      prev[0]?.text === text ? prev : [{ text, time }, ...prev].slice(0, HISTORY_CAP),
    );
  }, []);

  useEffect(() => {
    if (!agentId || !online || !live) return;
    let cancelled = false;
    let timer: number | undefined;
    let lastText: string | null = null;
    let unchanged = 0;

    const tick = async () => {
      if (cancelled) return;
      if (!document.hidden && !manualBusyRef.current) {
        try {
          const text = await collectTaskResult(
            agentId,
            paths.agents.clipboardGet(agentId),
            {},
            LIVE_TIMEOUT_MS,
          );
          if (cancelled || agentRef.current !== agentId) return;
          if (lastText === text) {
            unchanged += 1;
          } else {
            unchanged = 0;
            lastText = text;
            remember(text);
          }
        } catch {
          // A failed read must not toast on every tick; back off and retry.
          unchanged += 1;
        }
      }
      if (!cancelled) {
        const delay = Math.min(LIVE_MAX_MS, LIVE_BASE_MS * 2 ** Math.min(unchanged, 3));
        timer = window.setTimeout(() => void tick(), delay);
      }
    };

    void tick();
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [agentId, online, live, remember]);

  const handleGet = async () => {
    const text = await collect("get", paths.agents.clipboardGet(agentId), {
      storeResult: false,
      successText: t("agents.clipboard_got"),
      errorKey: "agents.clipboard_failed",
    });
    if (text !== null) remember(text);
  };

  const handleSet = async () => {
    if (!draft.trim()) return;
    const ok = await fire("set", paths.agents.clipboardSet(agentId), {
      body: { data: draft },
      successText: t("agents.clipboard_set_done"),
      errorKey: "agents.clipboard_failed",
    });
    if (ok) setDraft("");
  };

  const older = history.slice(1);

  return (
    <CollectCard
      className=""
      title={t("agents.clipboard_title")}
      icon={Clipboard}
      tone="info"
      headerRight={
        <div className="flex items-center gap-3">
          <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
            <Switch
              size="sm"
              checked={live}
              disabled={!online}
              onCheckedChange={(checked) => setLive(checked)}
              aria-label={t("agents.clipboard_live")}
            />
            {t("agents.clipboard_live")}
          </span>
          <Button size="sm" disabled={!online || busy !== null} onClick={() => void handleGet()}>
            {busy === "get" ? (
              <>
                <Spinner size="xs" /> {t("agents.clipboard_getting")}
              </>
            ) : (
              <>
                <ClipboardPaste className="size-4" /> {t("agents.clipboard_get")}
              </>
            )}
          </Button>
        </div>
      }
      emptyIcon={Clipboard}
      emptyTitle={t("agents.clipboard_empty")}
      emptyHint={t("agents.clipboard_empty_hint")}
      result={null}
      resultOverride={
        <div className="space-y-3">
          <div className="rounded-lg border border-border bg-muted/50 p-3">
            <div className="mb-1.5 flex items-center justify-between gap-2">
              <span className="flex items-center gap-2 text-xs font-medium text-foreground">
                {t("agents.clipboard_current")}
                {online && live && (
                  <span className="inline-flex items-center gap-1 text-micro-sm font-normal text-success-ink">
                    <span className="size-1.5 animate-pulse rounded-full bg-success" />
                    {t("agents.clipboard_live_on")}
                  </span>
                )}
              </span>
              <span className="flex items-center gap-2">
                {current && (
                  <span className="font-mono text-micro-sm text-muted-foreground">{current.time}</span>
                )}
                {current && (
                  <CopyButton text={current.text} label={t("agents.clipboard_title")} size="xs" />
                )}
              </span>
            </div>
            {current ? (
              <pre className="max-h-48 overflow-auto whitespace-pre-wrap break-words font-mono text-xs">
                {current.text || t("agents.clipboard_empty_text")}
              </pre>
            ) : (
              <p className="text-xs text-muted-foreground">
                {online && live ? t("agents.clipboard_live_waiting") : t("agents.clipboard_empty_hint")}
              </p>
            )}
          </div>

          {older.length > 0 && (
            <div>
              <div className="mb-1.5 text-xs font-medium text-muted-foreground">
                {t("agents.clipboard_history")}
              </div>
              <div className="max-h-56 space-y-2 overflow-auto">
                {older.map((h, i) => (
                  <div key={`${h.time}-${i}`} className="rounded-lg border border-border bg-muted/30 p-2.5">
                    <div className="mb-1 flex items-center justify-between gap-2">
                      <span className="font-mono text-xs text-muted-foreground">{h.time}</span>
                      <CopyButton text={h.text} label={t("agents.clipboard_title")} size="xs" />
                    </div>
                    <pre className="whitespace-pre-wrap break-words font-mono text-xs">
                      {h.text || t("agents.clipboard_empty_text")}
                    </pre>
                  </div>
                ))}
              </div>
            </div>
          )}

          {!online && history.length === 0 && (
            <EmptyState
              icon={Clipboard}
              title={t("agents.clipboard_empty")}
              message={t("agents.clipboard_empty_hint")}
            />
          )}
        </div>
      }
    >
      <div className="flex gap-2">
        <Textarea
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          placeholder={t("agents.clipboard_set_placeholder")}
          aria-label={t("agents.clipboard_set_placeholder")}
          className="min-h-16 flex-1 font-mono text-xs"
        />
        <Button
          size="sm"
          variant="outline"
          disabled={!online || busy !== null || !draft.trim()}
          onClick={() => void handleSet()}
          className="shrink-0 self-end"
        >
          {busy === "set" ? <Spinner size="xs" /> : <Send className="size-4" />}
          {t("agents.clipboard_set")}
        </Button>
      </div>
    </CollectCard>
  );
});
