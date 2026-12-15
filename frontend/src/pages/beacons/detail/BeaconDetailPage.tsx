import { registerFragment } from "@/lib/i18n";
import { enAgents } from "@/lib/i18n/fragments/en.agents";
import { enAI } from "@/lib/i18n/fragments/en.ai";
import { enCred } from "@/lib/i18n/fragments/en.cred";
import { enGenerate } from "@/lib/i18n/fragments/en.generate";
registerFragment(enAgents);
registerFragment(enAI);
registerFragment(enCred);
registerFragment(enGenerate);

import { useCallback, useEffect, useState, useMemo, useRef, memo, type ReactNode, lazy, Suspense } from "react";
import { useParams, useNavigate } from "react-router-dom";
import { Link } from "react-router-dom";
import { api, ApiError, pollTask } from "@/lib/api";
import { paths } from "@/lib/api-paths";
import { downloadText } from "@/lib/download";
import { copyText } from "@/lib/clipboard";
import { ConfirmModal } from "@/components/ui/confirm-modal";
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Card } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { PageContainer } from "@/components/ui/page-container";
import { cn } from "@/lib/utils";
import { toast } from "sonner";
import { useI18n } from "@/lib/i18n";
import { usePermissions } from "@/lib/hooks/usePermissions";
import { logger } from "@/lib/logger";
import { useInteractStore } from "@/lib/interact-store";
import { EmptyState } from "@/components/ui/empty-state";
import { Collapsible, CollapsibleContent } from "@/components/ui/collapsible";
import { Bug } from "lucide-react";
import { Banner } from "@/components/ui/banner";
import { AgentStatus, AgentDetail as AgentDetailExt } from "@/types/agent";

import AgentHeader from "./components/AgentHeader";
import AgentDetailChrome from "./components/AgentDetailChrome";
import AgentStatsGrid from "./components/AgentStatsGrid";
import AgentChildList from "./components/AgentChildList";
import AgentStatusBar from "./components/AgentStatusBar";
import QuickShellSection from "./components/QuickShellSection";
import { AISuggestCard } from "./components/AISuggestCard";
import NotesTagsSection from "./components/NotesTagsSection";
// Below-fold sections load on demand so the detail chunk parses faster.
const ConnectionLogSection = lazy(() => import("./components/ConnectionLogSection"));
const ClipboardSection = lazy(() => import("./components/ClipboardSection"));
import {
  buildAgentCopyText,
  buildAgentMarkdown,
  toLocalDateInput,
  type AgentDetailModel,
  type AgentDetailResponse,
  type LogEntry,
} from "./components/agent-detail-utils";
import { useAgentDetail } from "./hooks/useAgentDetail";
import { useAgentQuickShell } from "./hooks/useAgentQuickShell";
import { useAgentNotes } from "./hooks/useAgentNotes";
import { useAgentDangerActions } from "./hooks/useAgentDangerActions";
import { useAgentTaskSync } from "./hooks/useAgentTaskSync";
import { useMutation } from "@/lib/hooks/useMutation";
import { useErrorToast } from "@/lib/hooks/useErrorToast";
import { usePersistedState } from "@/lib/hooks/usePersistedState";
import { credActionBlockReason, credActionEndpoint, hasMimikatzModule, parseModuleNames, type ModuleAvailability } from "@/lib/cred-quality";
import { sessionActionQuality } from "./components/session-quality";
import { implantBlocksDest } from "@/lib/implant-version";

interface BeaconDetailPageProps {
  agentId?: string;
  onClose?: () => void;
}

export default memo(function BeaconDetailPage({ agentId: agentIdProp, onClose }: BeaconDetailPageProps = {}) {
  const { t } = useI18n();
  const { toastError, warnError } = useErrorToast();
  const { can, permissions } = usePermissions();
  const canReadFiles = permissions == null || can("files.read");
  const params = useParams();
  const navigate = useNavigate();
  const id = agentIdProp || (params?.id as string);
  const embedded = Boolean(onClose);
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;
  const [confirmUninstall, setConfirmUninstall] = useState(false);
  const [confirmKill, setConfirmKill] = useState(false);
  const [confirmKillDate, setConfirmKillDate] = useState(false);
  const [killDateValue, setKillDateValue] = useState("");
  const [confirmClearKillDate, setConfirmClearKillDate] = useState(false);
  const [confirmMigrate, setConfirmMigrate] = useState(false);
  const [migratePath, setMigratePath] = useState("");
  const confirmOpen = confirmUninstall || confirmKill || confirmKillDate || confirmClearKillDate || confirmMigrate;
  const confirmOpenRef = useRef(confirmOpen);
  confirmOpenRef.current = confirmOpen;
  const [childrenExpanded, setChildrenExpanded] = usePersistedState(`agents.detail.${id}.children`, false);

  const { data, setData, loading, loadError, reload: loadDetail, reloadThrottled } = useAgentDetail<AgentDetailResponse>(id);
  const status = (data?.agent?.status || "offline") as AgentStatus;
  useAgentTaskSync(id, status === "online", setData, reloadThrottled);

  const {
    command: shellCommand,
    setCommand: setShellCommand,
    shell: shellInterpreter,
    setShell: setShellInterpreter,
    history: shellHistory,
    sending: shellSending,
    expanded: shellExpanded,
    setExpanded: setShellExpanded,
    sendCommand: sendShellCommand,
  } = useAgentQuickShell(id, data?.agent?.os, t("agents.detail_command_sent"), t("agents.detail_command_send_failed"), `agents.detail.${id}.quick_shell`);

  const [sleepValue, setSleepValue] = useState(0);
  const [jitterValue, setJitterValue] = useState(0);
  const sleepDirtyRef = useRef(false);

  // Per-agent actions. The id effect below calls reset() on both, so a
  // completion that lands after the route id changed is discarded: it cannot
  // toast (or reload) against the agent the operator is now looking at.
  const {
    mutate: saveSleep,
    isPending: sleepSaving,
    reset: resetSleep,
  } = useMutation({
    fn: async ({ interval, jitter }: { interval: number; jitter: number }) => {
      await api.postJson(paths.agents.setSleep(id), { interval, jitter });
    },
    onSuccess: () => {
      toast.success(t("agents.sleep_updated").replace("{name}", data?.agent?.hostname || ""));
      sleepDirtyRef.current = false;
      void Promise.resolve(loadDetail());
    },
    onError: (e) => toastError(e, "agents.sleep_failed"),
  });
  // Route reuse: /beacons/[id] keeps the same component instance when
  // navigating parent → child, so per-agent editor state (dirty flag,
  // expanded task, etc.) must reset on id change — otherwise agent A's
  // unsent sleep edits get POSTed to agent B.
  useEffect(() => {
    sleepDirtyRef.current = false;
    resetSleep();
  }, [id, resetSleep]);

  const [mimikatzReady, setMimikatzReady] = useState<ModuleAvailability>(null);
  const [avProducts, setAvProducts] = useState<string[]>([]);
  const [avFetched, setAvFetched] = useState(false);
  const [avStatus, setAvStatus] = useState<"unknown" | "empty" | "products">("unknown");

  const {
    editing: editingNote,
    tags: editTags,
    setTags: setEditTags,
    notes: editNotes,
    setNotes: setEditNotes,
    saving: savingNote,
    startEditing: startEditNotes,
    cancelEditing: cancelEditNotes,
    save: handleSaveNote,
  } = useAgentNotes(id, loadDetail);
  const { busy: dangerBusy, killAgent: runKillAgent, uninstallAgent: runUninstallAgent, migrateAgent: runMigrateAgent, setKillDate: runSetKillDate, clearKillDate: runClearKillDate } = useAgentDangerActions(id, loadDetail);

  useEffect(() => {
    const handleKeydown = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement).tagName;
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return;
      if (confirmOpenRef.current) return;
      if (onCloseRef.current && e.key === "Escape") { onCloseRef.current(); return; }
      if (e.key === "s") navigate(`/beacons/${id}/shell`);
      else if (e.key === "f" && canReadFiles) navigate(`/beacons/${id}/files`);
      else if (e.key === "d") navigate(`/beacons/${id}/screen`);
      else if (e.key === "Escape") navigate("/beacons");
    };
    window.addEventListener("keydown", handleKeydown);
    return () => window.removeEventListener("keydown", handleKeydown);
  }, [canReadFiles, navigate, id]);

  useEffect(() => {
    const controller = new AbortController();
    api.get(paths.modules.list, { signal: controller.signal })
      .then((r) => setMimikatzReady(hasMimikatzModule(parseModuleNames(r))))
      // Leave availability unknown: a failed module-list query must not assert
      // that the agent is missing mimikatz.
      .catch(() => setMimikatzReady(null));
    return () => controller.abort();
  }, []);

  // Auto-fetch running AV (security hostinfo) — show in header without manual click
  useEffect(() => {
    if (!id || status !== "online" || avFetched) return;
    const controller = new AbortController();
    let cancelled = false;
    (async () => {
      try {
        const fd = new FormData();
        fd.set("category", "security");
        const dispatched = await api.postFormData(paths.agents.cmd(id, "hostinfo"), fd) as { task_id?: number };
        const taskId = dispatched.task_id;
        if (!taskId) return;
        await pollTask(id, taskId, { timeoutMs: 60000, signal: controller.signal });
        const task = await api.get(paths.agents.task(id, String(taskId)), { signal: controller.signal }) as { result?: string; data?: { result?: string } };
        const taskResult = (task as unknown as { result?: string }).result ?? task.data?.result ?? "";
        if (!taskResult || cancelled) return;
        const parsed = JSON.parse(taskResult) as { sections?: Record<string, { av_products?: Array<{ name?: string }> }> };
        const sec = parsed.sections?.security || (parsed.sections as Record<string, unknown>)?.Security as unknown as { av_products?: Array<{ name?: string }> } || {};
        const av = Array.isArray(sec.av_products) ? sec.av_products : [];
        const names = av.map((a) => String(a.name || "")).filter(Boolean);
        if (!cancelled) {
          setAvProducts(names);
          setAvStatus(names.length > 0 ? "products" : "empty");
          setAvFetched(true);
        }
      } catch (e) {
        // A failed probe must not read as "this host has no security products".
        if ((e as Error).name !== "AbortError" && !cancelled) {
          setAvStatus("unknown");
          setAvFetched(true);
        }
      }
    })();
    return () => { cancelled = true; controller.abort(); };
  }, [id, status, avFetched]);

  useEffect(() => {
    if (!data?.agent || sleepDirtyRef.current) return;
    setSleepValue(data.agent.current_interval ?? 0);
    setJitterValue(data.agent.current_jitter ?? 0);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- synced to the server values rather than the data object identity; sleepDirtyRef already guards unsaved edits.
  }, [data?.agent?.current_interval, data?.agent?.current_jitter]);

  const agent = data?.agent || ({} as AgentDetailModel);
  const rawTags = agent.tags || "";
  const tagsList = useMemo(() => (rawTags ? rawTags.split(",").map((tag) => tag.trim()).filter(Boolean) : []), [rawTags]);
  const note = agent.note || "";
  const handleStartEditNotes = useCallback(() => startEditNotes(rawTags, note), [startEditNotes, rawTags, note]);
  const childAgents: AgentDetailModel[] = data?.children || [];
  const logs: LogEntry[] = data?.logs || [];

  const quickAction = useCallback(
    async (action: string, label: string) => {
      const reason = credActionBlockReason(action, mimikatzReady);
      if (reason === "missing_module") {
        toast.error(t("cred.missing_module"));
        return;
      }
      if (reason === "module_status_unknown") {
        toast.error(t("cred.module_status_unknown"));
        return;
      }
      if (implantBlocksDest(agent.version, sessionActionQuality(action))) {
        toast.error(t("agents.version_unknown_dest"));
        return;
      }
      try {
        const suffix = credActionEndpoint(action) || (action === "beacon_now" ? "beacon_now" : "");
        const data = suffix
          ? await api.post(paths.agents.cmd(id, suffix), {})
          : await api.postJson(paths.toolkit.action(id), { action, param: "", shell: "" });
        const taskId = Number((data as { task_id?: number }).task_id);
        const queued = Number.isFinite(taskId) && taskId > 0;
        const kind = queued ? useInteractStore.getState().revealTask(id, taskId) : "offer";
        toast.success(t("agents.detail_action_queued", { label }), {
          action: kind === "offer" && queued
            ? {
                label: t("agents.dock_view_result"),
                onClick: () => useInteractStore.getState().open(id, { tab: "tasks", expandedTaskId: taskId }),
              }
            : undefined,
        });
      } catch (err) {
        if (err instanceof ApiError && err.status === 409) {
          // Approval conflict: a command-layer outcome, not a failure, so it
          // keeps the warning tone (text resolved through the shared rules).
          warnError(err, "agents.detail_action_failed", { label });
        } else {
          logger.error("quickAction failed", err);
          toastError(err, "agents.detail_action_failed", { label });
        }
      }
    },
    [id, t, mimikatzReady, agent.version, toastError, warnError],
  );

  const handleApplySleep = useCallback(() => {
    // Same bounds as the agents-list quick-sleep path: HTML min/max don't
    // stop typing, and Number("") === 0 would silently flip a beacon toward
    // real-time cadence.
    const interval = Number(sleepValue);
    const jitter = Number(jitterValue);
    if (!Number.isFinite(interval) || interval < 1 || interval > 86400 ||
        !Number.isFinite(jitter) || jitter < 0 || jitter > 100) {
      toast.error(t("agents.sleep_invalid"));
      return;
    }
    void saveSleep({ interval, jitter });
  }, [t, sleepValue, jitterValue, saveSleep]);

  const exportJSON = useCallback(() => {
    if (!data) return;
    downloadText(JSON.stringify(data, null, 2), `agent-${id}.json`, "application/json");
  }, [data, id]);

  const exportMarkdown = useCallback(() => {
    if (!data) return;
    downloadText(buildAgentMarkdown(data), `agent-${id}.md`, "text/markdown");
  }, [data, id]);

  const copyAllInfo = useCallback(async () => {
    if (!data) return;
    if (await copyText(buildAgentCopyText(data))) {
      toast.success(t("agents.detail_copied"));
    } else {
      toast.error(t("agents.detail_copy_failed"));
    }
  }, [data, t]);

  const handleToggleChildren = useCallback(() => setChildrenExpanded((v) => !v), [setChildrenExpanded]);

  const handleSetKillDate = useCallback(() => {
    const kd = agent?.kill_date;
    if (kd) {
      const d = new Date(kd);
      setKillDateValue(Number.isNaN(d.getTime()) ? kd.substring(0, 10) : toLocalDateInput(d));
    } else {
      const tomorrow = new Date();
      tomorrow.setDate(tomorrow.getDate() + 1);
      setKillDateValue(toLocalDateInput(tomorrow));
    }
    setConfirmKillDate(true);
  }, [agent?.kill_date]);

  const handleClearKillDate = useCallback(() => setConfirmClearKillDate(true), []);

  const handleKill = useCallback(() => setConfirmKill(true), []);
  const handleUninstall = useCallback(() => setConfirmUninstall(true), []);
  const handleMigrate = useCallback(() => {
    setMigratePath("");
    setConfirmMigrate(true);
  }, []);
  const handlePopOut = useCallback(() => useInteractStore.getState().open(id, { tab: "shell" }), [id]);
  const handleSleepChange = useCallback((v: number) => { sleepDirtyRef.current = true; setSleepValue(v); }, []);
  const handleJitterChange = useCallback((v: number) => { sleepDirtyRef.current = true; setJitterValue(v); }, []);

  const wrap = (body: ReactNode) => (
    <div className={cn("flex min-h-0 flex-col bg-background", embedded && "h-full")}>
      <AgentDetailChrome
        agentId={id}
        hostname={data?.agent?.hostname}
        status={data?.agent?.status as AgentStatus | undefined}
        embedded={embedded}
        onClose={onClose}
      />
      <div className={cn("min-h-0", embedded && "flex-1 overflow-y-auto px-(--page-pad-x) py-(--page-pad-y)")}>
        {body}
      </div>
    </div>
  );

  if (loading) {
    return wrap(
      <PageContainer embedded={embedded}>
        <div className="flex flex-col gap-(--page-gap)">
          <Skeleton className="h-4 w-24" />
          <Card className="p-(--card-spacing)"><div className="flex items-center gap-4">
            <Skeleton className="size-14 rounded-lg" />
            <div className="space-y-2"><Skeleton className="h-5 w-40" /><Skeleton className="h-3 w-60" /></div>
          </div></Card>
          <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">{[1,2,3,4].map((n) => (<Card key={n} className="p-(--card-spacing)"><Skeleton className="h-3 w-16 mb-2" /><Skeleton className="h-4 w-24" /></Card>))}</div>
        </div>
      </PageContainer>,
    );
  }

  if (!data) {
    return wrap(
      <PageContainer embedded={embedded}>
        <EmptyState
          icon={Bug}
          title={loadError ? t("agents.detail_load_failed") : t("agents.detail_not_found")}
          message={loadError ? t("agents.detail_load_error_msg") : t("agents.detail_not_found_msg")}
          action={
            <div className="flex items-center justify-center gap-3">
              {loadError && <Button variant="default" onClick={() => loadDetail()}>{t("agents.detail_retry")}</Button>}
              {onClose ? (
                <Button variant={loadError ? "outline" : "default"} onClick={onClose}>{t("agents.detail_back_to_agents")}</Button>
              ) : (
                <Button variant={loadError ? "outline" : "default"} render={<Link to="/beacons" />}>{t("agents.detail_back_to_agents")}</Button>
              )}
            </div>
          }
        />
      </PageContainer>,
    );
  }

  return wrap(
    <PageContainer className="relative" embedded={embedded}>
      {loadError && (
        <Banner tone="destructive" action={<Button variant="ghost" size="sm" onClick={() => loadDetail()}>{t("agents.detail_retry")}</Button>}>
          {t("agents.detail_load_error_msg")}
        </Banner>
      )}
      {!embedded && <AgentStatusBar agent={agent as Partial<AgentDetailExt>} agentId={id} status={status} />}
      <AgentHeader
        agent={agent as Partial<AgentDetailExt>}
        agentId={id}
        status={status}
        onQuickAction={quickAction}
        avProducts={avProducts}
        avStatus={avStatus}
        onKill={handleKill}
        onUninstall={handleUninstall}
        onMigrate={handleMigrate}
        onPopOut={handlePopOut}
      />

      {agent.kill_date && (() => {
            const kd = new Date(agent.kill_date);
            const days = Math.ceil((kd.getTime() - Date.now()) / 86400000);
            if (days <= 7 && days >= 0) return <Banner tone={days <= 2 ? "destructive" : "warning"}>{t("agents.detail_kill_date_countdown").replace("{days}", String(days))}</Banner>;
            if (days < 0) return <Banner tone="destructive">{t("agents.detail_kill_date_expired")}</Banner>;
            return null;
          })()}
      <div className="grid grid-cols-1 items-start gap-(--page-gap) lg:grid-cols-[minmax(0,1fr)_minmax(300px,360px)] xl:grid-cols-[minmax(0,1fr)_380px]">
        <div className="flex min-w-0 flex-col gap-(--page-gap)">
          {status === "online" && (
            <QuickShellSection
              expanded={shellExpanded}
              onExpandedChange={setShellExpanded}
              shellInterpreter={shellInterpreter}
              onShellChange={setShellInterpreter}
              command={shellCommand}
              onCommandChange={setShellCommand}
              history={shellHistory}
              sending={shellSending}
              onSend={sendShellCommand}
              os={agent.os}
            />
          )}

          <Suspense fallback={null}>
            <ClipboardSection agentId={id} online={status === "online"} />
          </Suspense>

          <NotesTagsSection
            editing={editingNote}
            tags={editTags}
            onTagsChange={setEditTags}
            notes={editNotes}
            onNotesChange={setEditNotes}
            saving={savingNote}
            onStartEdit={handleStartEditNotes}
            onCancelEdit={cancelEditNotes}
            onSave={handleSaveNote}
            displayTags={tagsList}
            note={note}
          />

          <Suspense fallback={null}><ConnectionLogSection logs={logs} /></Suspense>
        </div>

        <aside className="flex min-w-0 flex-col gap-(--page-gap) lg:sticky lg:top-4">
          <AISuggestCard agentId={id} online={status === "online"} />
          <AgentStatsGrid
            agent={agent as Partial<AgentDetailExt>}
            linkQuality={data?.link_quality}
            uptime={data?.uptime}
            timeSinceLastSeen={data?.time_since_last_seen}
            sleepValue={sleepValue}
            jitterValue={jitterValue}
            onSleepChange={handleSleepChange}
            onJitterChange={handleJitterChange}
            onApplySleep={handleApplySleep}
            sleepSaving={sleepSaving}
            status={status}
            childAgents={childAgents}
            childrenExpanded={childrenExpanded}
            onToggleChildren={handleToggleChildren}
            onExportJSON={exportJSON}
            onExportMarkdown={exportMarkdown}
            onCopyAllInfo={copyAllInfo}
            killDate={agent?.kill_date}
            onSetKillDate={handleSetKillDate}
            onClearKillDate={handleClearKillDate}
            rail
          />

          <Collapsible open={childrenExpanded} onOpenChange={setChildrenExpanded}>
            <CollapsibleContent>
              <AgentChildList childAgents={childAgents} />
            </CollapsibleContent>
          </Collapsible>
        </aside>
      </div>

      <ConfirmModal open={confirmKill} title={t("agents.kill_agent")} message={t("agents.kill_msg")} confirmText={t("agents.kill")} danger onConfirm={async () => { if (await runKillAgent()) setConfirmKill(false); }} onCancel={() => setConfirmKill(false)} />
      <ConfirmModal open={confirmUninstall} title={t("agents.uninstall_agent")} message={t("agents.uninstall_msg")} confirmText={t("agents.uninstall")} danger onConfirm={async () => { if (await runUninstallAgent()) setConfirmUninstall(false); }} onCancel={() => setConfirmUninstall(false)} />
      {confirmKillDate && (
        <Dialog open={confirmKillDate} onOpenChange={(v) => !v && setConfirmKillDate(false)}>
          <DialogContent size="sm" className="gap-0">
            <DialogHeader>
              <DialogTitle>{t("agents.detail_set_kill_date")}</DialogTitle>
            </DialogHeader>
            <div className="space-y-3 py-3">
              <p className="text-xs text-muted-foreground">{t("agents.detail_kill_date_msg")}</p>
              <Input type="date" value={killDateValue} onChange={(e) => setKillDateValue(e.target.value)} className="text-sm" />
            </div>
            <DialogFooter>
              <Button variant="ghost" size="sm" onClick={() => setConfirmKillDate(false)} disabled={!!dangerBusy}>{t("agents.detail_cancel")}</Button>
              <Button variant="destructive" size="sm" onClick={async () => { if (await runSetKillDate(killDateValue)) setConfirmKillDate(false); }} disabled={!!dangerBusy}>{t("agents.detail_set_kill_date")}</Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      )}
      <ConfirmModal open={confirmClearKillDate} title={t("agents.detail_clear_kill_date")} message={t("agents.detail_clear_kill_date_msg")} confirmText={t("agents.detail_clear")} danger onConfirm={async () => { if (await runClearKillDate()) setConfirmClearKillDate(false); }} onCancel={() => setConfirmClearKillDate(false)} />
      {confirmMigrate && (
        <Dialog open={confirmMigrate} onOpenChange={(v) => !v && setConfirmMigrate(false)}>
          <DialogContent size="sm" className="gap-0">
            <DialogHeader>
              <DialogTitle>{t("agents.migrate_agent")}</DialogTitle>
            </DialogHeader>
            <div className="space-y-3 py-3">
              <p className="text-xs text-muted-foreground">{t("agents.migrate_msg")}</p>
              <div>
                <span className="block text-xs font-medium text-muted-foreground mb-1.5">{t("agents.migrate_path_label")}</span>
                <Input
                  type="text"
                  value={migratePath}
                  onChange={(e) => setMigratePath(e.target.value)}
                  onKeyDown={(e) => { if (e.key === "Enter") { void (async () => { if (await runMigrateAgent(migratePath)) setConfirmMigrate(false); })(); } }}
                  placeholder={t("agents.migrate_path_placeholder")}
                  className="text-sm font-mono"
                />
              </div>
            </div>
            <DialogFooter>
              <Button variant="ghost" size="sm" onClick={() => setConfirmMigrate(false)} disabled={!!dangerBusy}>{t("agents.detail_cancel")}</Button>
              <Button variant="destructive" size="sm" onClick={async () => { if (await runMigrateAgent(migratePath)) setConfirmMigrate(false); }} disabled={!!dangerBusy}>{t("agents.migrate")}</Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      )}
    </PageContainer>,
  );
})