import { Suspense, lazy } from "react";
import { useI18n } from "@/lib/i18n";
import { useUrlState } from "@/lib/hooks/useUrlState";
import { PageContainer } from "@/components/ui/page-container";
import { PageSpinner } from "@/components/ui/spinner";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Activity, Bell, ListTodo, Network } from "lucide-react";
import { EVENTS_TABS, type EventsTab, type EventsTabDefinition } from "./types";
import EventsStream from "./EventsStream";

const TasksPageContent = lazy(() => import("../../tasks/TasksPageContent"));
const NotificationsPageContent = lazy(() => import("../../notifications/NotificationsPageContent"));
const TrafficPage = lazy(() => import("../../traffic/TrafficPage"));

/**
 * Declarative Events sub-tab registry. Adding a new module tab only requires
 * appending a definition here and extending EventsTab in ./types.
 */
export const EVENTS_TAB_REGISTRY: readonly EventsTabDefinition[] = [
  {
    id: "stream",
    labelKey: "events.tab_stream",
    icon: Activity,
    render: () => <EventsStream />,
  },
  {
    id: "tasks",
    labelKey: "events.tab_tasks",
    icon: ListTodo,
    render: () => (
      <Suspense fallback={<PageSpinner />}>
        <TasksPageContent embedded />
      </Suspense>
    ),
  },
  {
    id: "alerts",
    labelKey: "events.tab_alerts",
    icon: Bell,
    render: () => (
      <Suspense fallback={<PageSpinner />}>
        <NotificationsPageContent embedded />
      </Suspense>
    ),
  },
  {
    id: "traffic",
    labelKey: "events.tab_traffic",
    icon: Network,
    render: () => (
      <Suspense fallback={<PageSpinner />}>
        <TrafficPage embedded />
      </Suspense>
    ),
  },
];

export default function EventsPageContent() {
  const { t } = useI18n();
  const [tab, setTab] = useUrlState<EventsTab>("tab", "stream", EVENTS_TABS);

  return (
    <PageContainer
      title={t("events.title")}
      subtitle={t("events.subtitle")}
      icon={<Activity className="size-5" />}
    >
      <Tabs
        value={tab}
        onValueChange={(v) => {
          if (v && (EVENTS_TABS as readonly string[]).includes(v)) {
            setTab(v as EventsTab);
          }
        }}
      >
        <TabsList sticky>
          {EVENTS_TAB_REGISTRY.map((entry) => {
            const Icon = entry.icon;
            return (
              <TabsTrigger key={entry.id} value={entry.id} className="gap-1.5">
                <Icon className="size-3.5" />
                {t(entry.labelKey)}
              </TabsTrigger>
            );
          })}
        </TabsList>
        {EVENTS_TAB_REGISTRY.map((entry) => (
          <TabsContent key={entry.id} value={entry.id} className="mt-4">
            {entry.render()}
          </TabsContent>
        ))}
      </Tabs>
    </PageContainer>
  );
}
