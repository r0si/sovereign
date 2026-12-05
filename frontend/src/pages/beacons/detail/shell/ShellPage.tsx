import { registerFragment } from "@/lib/i18n";
import { enAgents } from "@/lib/i18n/fragments/en.agents";
registerFragment(enAgents);

import { useCallback, useEffect, useState, lazy, Suspense } from "react";
import { useParams } from "react-router-dom";

import { api } from "@/lib/api";
import { paths } from "@/lib/api-paths";
import { useI18n } from "@/lib/i18n";
import { StatusBadge } from "@/components/ui/status-indicator";
import { Spinner } from "@/components/ui/spinner";
import { POLL } from "@/lib/polling";
import { useVisibleInterval } from "@/lib/hooks/useVisibleInterval";
import { agentIdentityTitle, pickAgentField } from "@/lib/shell-ui";
import { useWS } from "@/lib/wsContext";
import type { AgentStatus } from "@/types/agent";
import ErrorBoundary from "@/components/ErrorBoundary";
import { PageContainer } from "@/components/ui/page-container";
import { WorkspaceToolbar } from "@/components/ui/workspace-toolbar";

const ShellTerminal = lazy(() => import("@/components/ShellTerminal")); // xterm is heavy; spinner fallback at usage below

interface AgentShellMeta {
  osType: string;
  hostname: string;
  username: string;
  lastSeen: string;
  status?: AgentStatus;
}

function guessOs(os?: string): string {
  const v = (os || "").toLowerCase();
  if (v.includes("linux") || v.includes("darwin") || v.includes("unix")) return "linux";
  if (v.includes("win")) return "windows";
  // Never claim Windows for an agent that did not report a recognisable OS.
  return "";
}

/**
 * One shell, addressed by the route (`/beacons/:id/shell`). The page owns no
 * chrome beyond the workspace toolbar: command history, completion and the
 * interpreter all live in the terminal itself, so there is no tab strip, no
 * beacon picker and no per-connector banner to keep in sync.
 */
export default function AgentShellPage() {
  const { t } = useI18n();
  const { id } = useParams();
  const agentId = id ?? "";
  const [meta, setMeta] = useState<AgentShellMeta | null>(null);
  const { subscribe, connected } = useWS();

  const loadMeta = useCallback(async (signal?: AbortSignal) => {
    if (!agentId) return;
    try {
      const data = await api.get(paths.agents.one(agentId), { signal });
      if (signal?.aborted) return;
      const raw = data as { agent?: Record<string, unknown>; Agent?: Record<string, unknown> };
      const ag = raw.agent || raw.Agent || {};
      const st = pickAgentField(ag, "status", "Status");
      setMeta({
        osType: guessOs(pickAgentField(ag, "os", "OS")),
        hostname: pickAgentField(ag, "hostname", "Hostname"),
        username: pickAgentField(ag, "username", "Username"),
        lastSeen: pickAgentField(ag, "last_seen", "LastSeen"),
        status: st === "online" || st === "stale" || st === "offline" ? st : undefined,
      });
    } catch {
      // Status is decoration here: the terminal itself reports command
      // failures, so a refresh failure must not toast on every poll.
    }
  }, [agentId]);

  useEffect(() => {
    const controller = new AbortController();
    void loadMeta(controller.signal);
    return () => controller.abort();
  }, [loadMeta]);

  // agent_online / agent_offline arrive over the WS: merge the status without
  // waiting for the drift poll. Without a socket the interval carries it.
  useEffect(() => subscribe((msg) => {
    if (msg.type !== "agent_online" && msg.type !== "agent_offline") return;
    if (String(msg.agent_id ?? "") !== agentId) return;
    const status: AgentStatus = msg.type === "agent_online"
      ? "online"
      : msg.status === "stale" ? "stale" : "offline";
    setMeta((prev) => (prev ? { ...prev, status } : prev));
  }), [subscribe, agentId]);

  useVisibleInterval(() => { void loadMeta(); }, connected ? POLL.wsDrift : POLL.shellStatus);

  return (
    <PageContainer variant="workspace" className="h-full bg-(--shell-terminal-bg) text-slate-100">
      <WorkspaceToolbar
        tone="terminal"
        title={agentId ? agentIdentityTitle(meta?.hostname, meta?.username, agentId) : t("shell.title")}
        badges={meta?.status ? <StatusBadge status={meta.status} pulse={meta.status === "online"} /> : null}
      />
      <div className="relative flex min-h-0 flex-1 flex-col">
        {agentId ? (
          <ErrorBoundary resetKey={agentId}>
            <Suspense fallback={(
              <div className="flex h-full items-center justify-center bg-(--shell-terminal-bg)">
                <Spinner />
              </div>
            )}>
              <ShellTerminal
                agentId={agentId}
                osType={meta?.osType}
                hostname={meta?.hostname}
                username={meta?.username}
                lastSeen={meta?.lastSeen}
                status={meta?.status}
                className="relative flex min-h-0 flex-1 flex-col overflow-hidden"
              />
            </Suspense>
          </ErrorBoundary>
        ) : (
          <div className="flex flex-1 items-center justify-center text-sm text-slate-500">
            {t("shell.session_hint")}
          </div>
        )}
      </div>
    </PageContainer>
  );
}
