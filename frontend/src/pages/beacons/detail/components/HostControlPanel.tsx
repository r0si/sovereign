import { memo, useCallback, useEffect, useState } from "react";
import { api } from "@/lib/api";
import { paths } from "@/lib/api-paths";
import { collectTaskResult } from "./task-collect";
import { useI18n } from "@/lib/i18n";
import { useErrorToast } from "@/lib/hooks/useErrorToast";
import { useConfirm } from "@/lib/hooks/useConfirm";
import { toast } from "sonner";
import { SectionCard } from "@/components/ui/section-card";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { CopyButton } from "@/components/ui/copy-button";
import { Spinner } from "@/components/ui/spinner";
import {
  AppWindow, Clipboard, Cpu, Download, KeyRound, Keyboard, Play,
  Search, Shield, Square, Trash2,
} from "lucide-react";

type HostTab = "process" | "recon" | "registry" | "clipboard" | "keylogger" | "windows";

interface HostControlPanelProps {
  agentId: string;
  online: boolean;
}

const TABS: { id: HostTab; labelKey: string; icon: typeof Cpu }[] = [
  { id: "process", labelKey: "agents.detail_process_list", icon: Cpu },
  { id: "recon", labelKey: "agents.recon_title", icon: Shield },
  { id: "registry", labelKey: "agents.registry_title", icon: KeyRound },
  { id: "clipboard", labelKey: "agents.clipboard_title", icon: Clipboard },
  { id: "keylogger", labelKey: "agents.keylog_title", icon: Keyboard },
  { id: "windows", labelKey: "agents.window_title", icon: AppWindow },
];

/**
 * Compact SilverFox-style host control workspace: one tab per classic
 * remote-control function (processes, recon, registry, clipboard, keylogger,
 * windows), every action dispatched through the existing agent task API and
 * the result rendered in place.
 */
export default memo(function HostControlPanel({ agentId, online }: HostControlPanelProps) {
  const { t } = useI18n();
  const { toastError } = useErrorToast();
  const { confirm, modal } = useConfirm();
  const [tab, setTab] = useState<HostTab>("process");
  const [busy, setBusy] = useState<string | null>(null);
  const [outputs, setOutputs] = useState<Partial<Record<HostTab, string>>>({});

  const [pid, setPid] = useState("");
  const [regKey, setRegKey] = useState("");
  const [regData, setRegData] = useState("");
  const [clipDraft, setClipDraft] = useState("");
  const [windowTarget, setWindowTarget] = useState("");

  // Per-agent drafts and results belong to the previous host: reset on switch.
  useEffect(() => {
    setTab("process");
    setBusy(null);
    setOutputs({});
    setPid("");
    setRegKey("");
    setRegData("");
    setClipDraft("");
    setWindowTarget("");
  }, [agentId]);

  const collect = useCallback(async (
    key: string,
    targetTab: HostTab,
    suffix: string,
    body: Record<string, string> = {},
    errorKey = "agents.recon_failed",
  ) => {
    if (!online || busy) return;
    setBusy(key);
    try {
      const out = await collectTaskResult(agentId, paths.agents.cmd(agentId, suffix), body, 60_000);
      setOutputs((prev) => ({ ...prev, [targetTab]: out }));
    } catch (e) {
      toastError(e, errorKey);
    } finally {
      setBusy(null);
    }
  }, [agentId, busy, online, toastError]);

  const fire = useCallback(async (
    key: string,
    suffix: string,
    body: Record<string, string>,
    okKey: string,
    errorKey: string,
  ) => {
    if (!online || busy) return false;
    setBusy(key);
    try {
      await api.post(paths.agents.cmd(agentId, suffix), body);
      toast.success(t(okKey));
      return true;
    } catch (e) {
      toastError(e, errorKey);
      return false;
    } finally {
      setBusy(null);
    }
  }, [agentId, busy, online, t, toastError]);

  const handleProcessAction = async (action: "killproc" | "suspend" | "resume") => {
    if (!/^\d+$/.test(pid)) {
      toast.error(t("agents.proc_invalid_pid"));
      return;
    }
    if (action === "killproc") {
      const ok = await confirm({ message: t("agents.proc_kill_confirm", { pid }), danger: true });
      if (!ok) return;
    }
    const done = await fire(action, action, { target: pid }, "agents.proc_action_queued", "agents.proc_action_failed");
    if (done) setPid("");
  };

  const handleRegistryRead = () => {
    if (!regKey.trim()) {
      toast.error(t("agents.registry_key_required"));
      return;
    }
    void collect("reg-get", "registry", "reg/get", { key: regKey.trim() }, "agents.registry_failed");
  };

  const handleRegistryWrite = () => {
    if (!regKey.trim()) {
      toast.error(t("agents.registry_key_required"));
      return;
    }
    void fire("reg-set", "reg/set", { path: regKey.trim(), data: regData }, "agents.registry_set_ok", "agents.registry_failed");
  };

  const handleRegistryDelete = async () => {
    if (!regKey.trim()) {
      toast.error(t("agents.registry_key_required"));
      return;
    }
    const ok = await confirm({ message: t("agents.registry_delete_confirm", { key: regKey.trim() }), danger: true });
    if (!ok) return;
    const done = await fire("reg-delete", "reg/delete", { key: regKey.trim() }, "agents.registry_deleted", "agents.registry_failed");
    if (done) setRegKey("");
  };

  const outputFor = (targetTab: HostTab) => outputs[targetTab] ?? null;

  return (
    <SectionCard
      title={t("agents.host_control_title")}
      icon={Cpu}
      tone="primary"
      className="rounded-lg"
    >
      <div className="space-y-3 p-(--card-spacing)">
        {!online && (
          <p role="status" className="rounded-lg border border-warning/30 bg-warning/10 px-3 py-2 text-xs text-warning-ink">
            {t("agents.host_control_offline")}
          </p>
        )}
        <Tabs value={tab} onValueChange={(v) => { if (typeof v === "string") setTab(v as HostTab); }}>
          <TabsList className="flex w-full flex-wrap justify-start gap-0.5 rounded-lg p-1">
            {TABS.map(({ id: tabId, labelKey, icon: Icon }) => (
              <TabsTrigger key={tabId} value={tabId} className="rounded-md px-2 py-1 text-micro-sm">
                <Icon className="size-3.5" />
                <span>{t(labelKey)}</span>
              </TabsTrigger>
            ))}
          </TabsList>

          <TabsContent value="process" className="space-y-3">
            <div className="flex flex-wrap items-end gap-2">
              <Button
                size="sm"
                disabled={!online || busy !== null}
                onClick={() => void collect("ps", "process", "ps", {}, "agents.proc_collect_failed")}
              >
                {busy === "ps" ? <Spinner size="xs" /> : <Play className="size-3.5" />}
                {t("agents.proc_collect")}
              </Button>
              <div className="min-w-32 flex-1">
                <Label htmlFor="host-control-pid" className="mb-1 block text-micro-sm">{t("agents.detail_process_list")}</Label>
                <Input
                  id="host-control-pid"
                  value={pid}
                  onChange={(e) => setPid(e.target.value)}
                  placeholder={t("agents.proc_pid_ph")}
                  className="h-8 font-mono text-xs"
                />
              </div>
              <div className="flex flex-wrap gap-2">
                <Button size="sm" variant="outline" disabled={!online || busy !== null} onClick={() => void handleProcessAction("killproc")}>
                  {busy === "killproc" ? <Spinner size="xs" /> : <Square className="size-3.5" />}
                  {t("agents.proc_kill")}
                </Button>
                <Button size="sm" variant="outline" disabled={!online || busy !== null} onClick={() => void handleProcessAction("suspend")}>
                  {t("agents.proc_suspend")}
                </Button>
                <Button size="sm" variant="outline" disabled={!online || busy !== null} onClick={() => void handleProcessAction("resume")}>
                  {t("agents.proc_resume")}
                </Button>
              </div>
            </div>
            <OutputBlock text={outputFor("process")} title={t("agents.proc_raw")} empty={t("agents.proc_empty_title")} hint={t("agents.proc_empty_msg")} />
          </TabsContent>

          <TabsContent value="recon" className="space-y-3">
            <div className="flex flex-wrap gap-2">
              {(["services", "users", "netstat", "av"] as const).map((kind) => (
                <Button
                  key={kind}
                  size="sm"
                  variant="outline"
                  disabled={!online || busy !== null}
                  onClick={() => void collect(kind, "recon", kind, {}, "agents.recon_failed")}
                >
                  {busy === kind ? <Spinner size="xs" /> : <Search className="size-3.5" />}
                  {t(`agents.recon_${kind}`)}
                </Button>
              ))}
            </div>
            <OutputBlock text={outputFor("recon")} title={t("agents.recon_title")} empty={t("agents.recon_empty_title")} hint={t("agents.recon_empty_hint")} />
          </TabsContent>

          <TabsContent value="registry" className="space-y-3">
            <div className="flex flex-wrap items-end gap-2">
              <div className="min-w-48 flex-1">
                <Label htmlFor="host-control-reg-key" className="mb-1 block text-micro-sm">{t("agents.registry_key")}</Label>
                <Input
                  id="host-control-reg-key"
                  value={regKey}
                  onChange={(e) => setRegKey(e.target.value)}
                  placeholder={t("agents.registry_key_ph")}
                  className="h-8 font-mono text-xs"
                />
              </div>
              <Button size="sm" variant="outline" disabled={!online || busy !== null} onClick={handleRegistryRead}>
                {busy === "reg-get" ? <Spinner size="xs" /> : <Search className="size-3.5" />}
                {t("agents.registry_get")}
              </Button>
            </div>
            <div className="flex flex-wrap items-end gap-2">
              <div className="min-w-48 flex-1">
                <Label htmlFor="host-control-reg-data" className="mb-1 block text-micro-sm">{t("agents.registry_data")}</Label>
                <Input
                  id="host-control-reg-data"
                  value={regData}
                  onChange={(e) => setRegData(e.target.value)}
                  placeholder={t("agents.registry_data_ph")}
                  className="h-8 font-mono text-xs"
                />
              </div>
              <Button size="sm" disabled={!online || busy !== null} onClick={handleRegistryWrite}>
                {t("agents.registry_set")}
              </Button>
              <Button size="sm" variant="destructive" disabled={!online || busy !== null} onClick={() => void handleRegistryDelete()}>
                {busy === "reg-delete" ? <Spinner size="xs" /> : <Trash2 className="size-3.5" />}
                {t("agents.registry_delete")}
              </Button>
            </div>
            <OutputBlock text={outputFor("registry")} title={t("agents.registry_empty")} empty={t("agents.registry_empty_title")} hint={t("agents.registry_empty_hint")} />
          </TabsContent>

          <TabsContent value="clipboard" className="space-y-3">
            <div className="flex gap-2">
              <Textarea
                value={clipDraft}
                onChange={(e) => setClipDraft(e.target.value)}
                placeholder={t("agents.clipboard_set_placeholder")}
                aria-label={t("agents.clipboard_set_placeholder")}
                className="min-h-16 flex-1 font-mono text-xs"
              />
              <div className="flex shrink-0 flex-col gap-2">
                <Button size="sm" disabled={!online || busy !== null} onClick={() => void collect("clip-get", "clipboard", "clipboard/get", {}, "agents.clipboard_failed")}>
                  {busy === "clip-get" ? <Spinner size="xs" /> : <Download className="size-3.5" />}
                  {t("agents.clipboard_get")}
                </Button>
                <Button size="sm" variant="outline" disabled={!online || busy !== null || !clipDraft.trim()} onClick={() => void fire("clip-set", "clipboard/set", { data: clipDraft }, "agents.clipboard_set_done", "agents.clipboard_failed").then((ok) => { if (ok) setClipDraft(""); })}>
                  {t("agents.clipboard_set")}
                </Button>
              </div>
            </div>
            <OutputBlock text={outputFor("clipboard")} title={t("agents.clipboard_current")} empty={t("agents.clipboard_empty")} hint={t("agents.clipboard_empty_hint")} />
          </TabsContent>

          <TabsContent value="keylogger" className="space-y-3">
            <div className="flex flex-wrap gap-2">
              <Button size="sm" disabled={!online || busy !== null} onClick={() => void fire("key-start", "keylogger/start", {}, "agents.keylog_started", "agents.keylog_failed")}>
                {busy === "key-start" ? <Spinner size="xs" /> : <Play className="size-3.5" />}
                {t("agents.keylog_start")}
              </Button>
              <Button size="sm" variant="outline" disabled={!online || busy !== null} onClick={() => void fire("key-stop", "keylogger/stop", {}, "agents.keylog_stopped", "agents.keylog_failed")}>
                <Square className="size-3.5" />
                {t("agents.keylog_stop")}
              </Button>
              <Button size="sm" variant="outline" disabled={!online || busy !== null} onClick={() => void collect("key-dump", "keylogger", "keylogger/dump", {}, "agents.keylog_failed")}>
                {busy === "key-dump" ? <Spinner size="xs" /> : <Download className="size-3.5" />}
                {t("agents.keylog_dump")}
              </Button>
            </div>
            <OutputBlock text={outputFor("keylogger")} title={t("agents.keylog_title")} empty={t("agents.keylog_empty_title")} hint={t("agents.keylog_empty_hint")} />
          </TabsContent>

          <TabsContent value="windows" className="space-y-3">
            <div className="flex flex-wrap items-end gap-2">
              <Button size="sm" disabled={!online || busy !== null} onClick={() => void collect("win-list", "windows", "window/list", {}, "agents.window_failed")}>
                {busy === "win-list" ? <Spinner size="xs" /> : <Search className="size-3.5" />}
                {t("agents.window_list")}
              </Button>
              <div className="min-w-40 flex-1">
                <Label htmlFor="host-control-window" className="mb-1 block text-micro-sm">{t("agents.window_col_title")}</Label>
                <Input
                  id="host-control-window"
                  value={windowTarget}
                  onChange={(e) => setWindowTarget(e.target.value)}
                  placeholder={t("agents.window_close_target_ph")}
                  className="h-8 font-mono text-xs"
                />
              </div>
              <Button size="sm" variant="destructive" disabled={!online || busy !== null || !windowTarget.trim()} onClick={() => void fire("win-close", "window/close", { target: windowTarget.trim() }, "agents.window_closed", "agents.window_failed").then((ok) => { if (ok) setWindowTarget(""); })}>
                {busy === "win-close" ? <Spinner size="xs" /> : <Square className="size-3.5" />}
                {t("agents.window_close")}
              </Button>
            </div>
            <OutputBlock text={outputFor("windows")} title={t("agents.window_title")} empty={t("agents.window_empty")} hint={t("agents.window_empty_hint")} />
          </TabsContent>
        </Tabs>
      </div>
      {modal}
    </SectionCard>
  );
});

function OutputBlock({ text, title, empty, hint }: { text: string | null; title: string; empty: string; hint: string }) {
  if (text === null) {
    return (
      <div className="rounded-lg border border-dashed border-border bg-muted/30 px-3 py-4 text-center">
        <p className="text-xs font-medium text-foreground">{empty}</p>
        <p className="mt-1 text-micro-sm text-muted-foreground">{hint}</p>
      </div>
    );
  }
  return (
    <div>
      <div className="mb-1 flex items-center justify-between gap-2">
        <span className="truncate font-mono text-xs text-muted-foreground">{title}</span>
        <CopyButton text={text} label={title} size="xs" />
      </div>
      <pre className="max-h-72 overflow-auto whitespace-pre-wrap break-words rounded-lg border border-border bg-code-bg p-3 font-mono text-xs text-code-text">
        {text || "(empty)"}
      </pre>
    </div>
  );
}
