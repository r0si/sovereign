import { lazy, Suspense } from "react";
import { useSearchParams } from "react-router-dom";
import { registerFragment, useI18n } from "@/lib/i18n";
import { enAgents } from "@/lib/i18n/fragments/en.agents";
import { enSettings } from "@/lib/i18n/fragments/en.settings";
import { PageContainer } from "@/components/ui/page-container";
import { PageSpinner } from "@/components/ui/spinner";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useAppStore } from "@/lib/store";
import { canAny } from "@/lib/permissions";
import type { PermissionKey } from "@/lib/permission-keys";

registerFragment(enAgents);
registerFragment(enSettings);

const tools = [
  { id: "tags", label: "nav.tags", perms: ["agents.read"] as PermissionKey[], Page: lazy(() => import("@/pages/tags/TagsPage")) },
  { id: "groups", label: "nav.groups", perms: ["groups.read"] as PermissionKey[], Page: lazy(() => import("@/pages/groups/GroupsPage")) },
  { id: "autotag", label: "nav.autotag", perms: ["settings.read"] as PermissionKey[], Page: lazy(() => import("@/pages/autotag/AutoTagPage")) },
];

export default function AssetOrganizationPage() {
  const { t } = useI18n();
  const [params, setParams] = useSearchParams();
  const permissions = useAppStore(state => state.currentPermissions);
  const visible = permissions ? tools.filter(tool => canAny(permissions, tool.perms)) : [];
  const active = visible.find(tool => tool.id === params.get("tab")) ?? visible[0];
  return <PageContainer title={t("asset_org.title")} subtitle={t("asset_org.subtitle")} variant="wide">
    {active ? <Tabs value={active.id} onValueChange={value => {
      if (!value || !visible.some(tool => tool.id === value)) return;
      setParams(previous => { const next = new URLSearchParams(previous); next.set("tab", value); return next; });
    }}>
      <TabsList className="flex h-auto flex-wrap" aria-label={t("asset_org.title")}>
        {visible.map(tool => <TabsTrigger key={tool.id} value={tool.id}>{t(tool.label)}</TabsTrigger>)}
      </TabsList>
      {visible.map(({ id, Page }) => <TabsContent key={id} value={id}>
        {active.id === id && <Suspense fallback={<PageSpinner />}><Page embedded /></Suspense>}
      </TabsContent>)}
    </Tabs> : permissions ? <p role="alert" className="text-sm text-muted-foreground">{t("forbidden.message")}</p> : <PageSpinner />}
  </PageContainer>;
}
