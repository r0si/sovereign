
import { useEffect, useState, useCallback, useRef } from "react";
import { api } from "@/lib/api";
import { paths } from "@/lib/api-paths";

import { PageSpinner } from "@/components/ui/spinner";
import { PageContainer } from "@/components/ui/page-container";
import { AgentLoadError } from "@/components/AgentLoadError";
import { useAgentList } from "@/lib/hooks/useAgentList";
import { useApiResource } from "@/lib/hooks/useApiResource";
import { POLL } from "@/lib/polling";
import { Card } from "@/components/ui/card";
import { SectionCard } from "@/components/ui/section-card";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { toast } from "sonner";
import { ArrowRight, Bug, Link, Network, Pencil, Waypoints, X } from "lucide-react";
import { Spinner } from "@/components/ui/spinner";
import { DataError } from "@/components/ui/data-state";
import { useI18n } from "@/lib/i18n";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogFooter,
} from "@/components/ui/dialog";

interface ChainNode {
  id: string;
  hostname: string;
  parent_id: string;
}

export default function ChainPage({ embedded = false }: { embedded?: boolean } = {}) {
  const { t } = useI18n();

  const { agents, error: agentListError } = useAgentList();
  const [selectedAgent, setSelectedAgent] = useState<string>("");
  const [chain, setChain] = useState<string[]>([]);
  const [chainLoading, setChainLoading] = useState(false);
  const [chainError, setChainError] = useState<string | null>(null);
  const [showModal, setShowModal] = useState(false);
  const [actionMsg, setActionMsg] = useState<string | null>(null);
  const chainAbortRef = useRef<AbortController | null>(null);

  const { data: graphData, loading: graphLoading, refresh } = useApiResource<{ nodes: ChainNode[] }>({
    fetcher: async () => {
      const data = await api.get<{ nodes: ChainNode[] }>(paths.chain.graph);
      return data;
    },
    toastThrottleMs: POLL.toastThrottle,
    errorMessage: t("chain.load_failed"),
  });
  const graph = graphData?.nodes || [];

  const loadChain = useCallback(async (agentId: string) => {
    chainAbortRef.current?.abort();
    if (!agentId) {
      setChain([]);
      setChainLoading(false);
      return;
    }
    setChainLoading(true);
    setChainError(null);
    const controller = new AbortController();
    chainAbortRef.current = controller;
    try {
      const data = await api.get<{ chain: string[] }>(paths.agents.chain(agentId), { signal: controller.signal });
      if (controller.signal.aborted) return;
      setChain(data.chain || []);
    } catch (err) {
      if (controller.signal.aborted) return;
      // chain === [] means "direct to C2". Rendering that while the request is
      // in flight (or after it failed) states a routing fact we do not know.
      setChain([]);
      setChainError(err instanceof Error ? err.message : t("chain.load_proxy_failed"));
      toast.error(t("chain.load_proxy_failed"));
    } finally {
      if (!controller.signal.aborted) setChainLoading(false);
      if (chainAbortRef.current === controller) chainAbortRef.current = null;
    }
  }, [t]);

  useEffect(() => () => chainAbortRef.current?.abort(), []);

  useEffect(() => {
    if (selectedAgent) {
      loadChain(selectedAgent);
    } else {
      setChain([]);
    }
  }, [selectedAgent, loadChain]);

  const getAgentInfo = (id: string) => {
    return agents.find((a) => a.id === id);
  };

  const handleSetParent = async (parentId: string) => {
    if (!selectedAgent) return;
    try {
      await api.postJson(paths.agents.chainSet(selectedAgent), {
        parent_id: parentId,
      });
      setActionMsg(t("chain.parent_set", { id: parentId }));
      setShowModal(false);
      loadChain(selectedAgent);
      refresh();
    } catch {
      setActionMsg(t("chain.set_failed"));
    }
  };

  const handleClearChain = async () => {
    if (!selectedAgent) return;
    try {
      await api.postJson(paths.agents.chainClear(selectedAgent), {});
      setActionMsg(t("chain.cleared"));
      loadChain(selectedAgent);
      refresh();
    } catch {
      setActionMsg(t("chain.clear_failed"));
    }
  };

  const selectedInfo = getAgentInfo(selectedAgent);
  const availableParents = agents.filter((a) => a.id !== selectedAgent);

  if (graphLoading) {
    return embedded ? <PageSpinner /> : <PageContainer title={t("chain.multi_hop")} subtitle={t("chain.subtitle")}><PageSpinner /></PageContainer>;
  }

  const content = (
    <>
      {/* Agent Selector */}
      <Card className="p-(--card-spacing) mb-6">
        <Label className="mb-2 block">{t("chain.select_agent")}</Label>
        <AgentLoadError message={agentListError} className="mb-2" />
        <Select value={selectedAgent} onValueChange={(v) => setSelectedAgent(v ?? "")}>
          <SelectTrigger className="w-full">
            <SelectValue placeholder={t("chain.select_agent_placeholder")} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="">{t("chain.select_agent_placeholder")}</SelectItem>
            {agents.map((a) => (
              <SelectItem key={a.id || ""} value={a.id || ""}>
                {a.hostname} ({a.ip}) — {(a.id || "").substring(0, 8)}...
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </Card>

      {selectedAgent && (
        <>
          {/* Current Configuration */}
          <SectionCard
            title={t("chain.current_chain")}
            icon={Waypoints}
            tone="primary"
            headerAccent
            className="mb-6"
          >
            <div className="p-(--card-spacing)">
            {chainLoading ? (
              <div className="flex items-center gap-2 text-sm text-muted-foreground">
                <Spinner size="sm" />{t("common.loading")}
              </div>
            ) : chainError ? (
              <DataError message={chainError} onRetry={() => { void loadChain(selectedAgent); }} className="py-6" />
            ) : chain.length > 0 ? (
              <div className="flex flex-wrap items-center gap-2 text-sm">
                {chain.map((id, idx) => {
                  const info = getAgentInfo(id);
                  return (
                    <span key={id} className="flex items-center gap-1">
                      <Badge variant="secondary" className="font-mono text-xs">
                        {info ? `${info.hostname}` : id.substring(0, 8)}
                      </Badge>
                      {idx < chain.length - 1 && (
                        <ArrowRight className="size-4" />
                      )}
                    </span>
                  );
                })}
                <ArrowRight className="size-4" />
                <Badge variant="success" className="text-xs font-medium">
                  {t("chain.c2")}
                </Badge>
              </div>
            ) : (
              <div className="flex items-center gap-2 text-sm text-muted-foreground">
                <Badge variant="secondary" className="font-mono text-xs">
                  {selectedInfo ? selectedInfo.hostname : selectedAgent.substring(0, 8)}
                </Badge>
                <ArrowRight className="size-4" />
                <Badge variant="success" className="text-xs font-medium">
                  {t("chain.c2_direct")}
                </Badge>
              </div>
            )}
            </div>
          </SectionCard>

          {/* Actions */}
          <div className="flex flex-wrap gap-3 mb-6">
            <Button
              size="sm"
              onClick={() => setShowModal(true)}
            >
              <Pencil className="size-4" /> {t("chain.set_parent")}
            </Button>
            <Button
              size="sm"
              variant="destructive"
              onClick={handleClearChain}
            >
              <X className="size-4" /> {t("chain.clear_chain")}
            </Button>
          </div>

          {/* Parent Selection Dialog */}
          <Dialog open={showModal} onOpenChange={setShowModal}>
            <DialogContent size="md">
              <DialogHeader>
                <DialogTitle>{t("chain.set_proxy_parent")}</DialogTitle>
              </DialogHeader>
              <p className="text-sm text-muted-foreground">
                {t("chain.select_parent_desc", { name: selectedInfo?.hostname || selectedAgent.substring(0, 8) })}
              </p>
              <div className="max-h-60 overflow-y-auto space-y-1">
                {availableParents.length === 0 ? (
                  <p className="text-xs text-muted-foreground py-4 text-center">{t("chain.no_other_agents")}</p>
                ) : (
                  availableParents.map((a) => (
                    <Button
                      variant="ghost"
                      size="sm"
                      key={a.id || ""}
                      onClick={() => a.id && handleSetParent(a.id)}
                      className="w-full justify-start text-left h-auto px-3 py-2"
                    >
                      <Bug className="size-4" />
                      <span className="font-medium text-foreground">{a.hostname}</span>
                      <span className="text-muted-foreground ml-1">({a.ip})</span>
                      <span className="text-micro-sm text-muted-foreground font-mono ml-auto">{(a.id || "").substring(0, 8)}...</span>
                    </Button>
                  ))
                )}
              </div>
              <DialogFooter>
                <Button variant="outline" size="sm" onClick={() => setShowModal(false)}>
                  {t("common.cancel")}
                </Button>
              </DialogFooter>
            </DialogContent>
          </Dialog>

          {/* Chain Visualization - Full Topology */}
          {graph.length > 0 && (
            <SectionCard
              title={t("chain.topology_view")}
              icon={Network}
              tone="info"
              headerAccent
              className="mb-6"
            >
              <div className="space-y-2 p-(--card-spacing)">
                {graph
                  .filter((n) => n.parent_id || n.id === selectedAgent)
                  .map((node) => {
                    const info = getAgentInfo(node.id);
                    return (
                      <div key={node.id} className="flex items-center gap-2">
                        <div className={`px-3 py-1.5 rounded-lg text-xs font-mono ${
                          node.id === selectedAgent
                            ? "bg-primary/10 text-primary ring-2 ring-primary/60"
                            : node.parent_id === ""
                            ? "bg-success/10 dark:bg-success/30 text-success-ink dark:text-success-ink"
                            : "bg-muted text-foreground"
                        }`}>
                          {info ? `${info.hostname} (${info.ip})` : node.id.substring(0, 12)}
                        </div>
                        {node.parent_id ? (
                          <>
                            <ArrowRight className="size-4" />
                            <span className="text-xs text-muted-foreground">
                              via {getAgentInfo(node.parent_id)?.hostname || node.parent_id.substring(0, 8)}
                            </span>
                          </>
                        ) : (
                          <>
                            <ArrowRight className="size-4" />
                            <Badge variant="success" className="text-micro-sm font-medium">
                              C2
                            </Badge>
                          </>
                        )}
                      </div>
                    );
                  })}
              </div>
            </SectionCard>
          )}
        </>
      )}

      {/* Action Message */}
      {actionMsg && (
        <Card className="p-(--card-spacing) mb-6 flex items-center justify-between">
          <span className="text-sm text-foreground">{actionMsg}</span>
          <Button variant="ghost" size="sm" onClick={() => setActionMsg(null)}>
            <X className="size-4" />
          </Button>
        </Card>
      )}
    </>
  );

  return embedded ? content : (
    <PageContainer title={t("chain.multi_hop")} icon={<Link className="size-4" />} subtitle={t("chain.subtitle")}>
      {content}
    </PageContainer>
  );
}
