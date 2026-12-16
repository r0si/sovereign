import { lazy, Suspense, type ComponentType, type ReactNode } from "react";
import {
  createBrowserRouter,
  Outlet,
  Navigate,
  useLocation,
  type To,
} from "react-router-dom";
import { PageSpinner } from "@/components/ui/spinner";
import ErrorBoundary from "@/components/ErrorBoundary";
import AppLayout from "@/components/AppLayout";
import RouterErrorView from "@/components/RouterErrorView";
import { useCurrentUserBootstrap } from "@/components/ClientProvider";
import DeferredToaster from "@/components/DeferredToaster";
import { I18nProvider } from "@/lib/i18n";
import { useZhFragment } from "@/lib/i18n";
import { WebSocketProvider } from "@/lib/wsContext";
import NotFound from "@/pages/NotFound";
import Forbidden from "@/pages/forbidden/ForbiddenPage";
import { ROUTE_PAGE_IMPORTS } from "@/lib/route-imports";
import { useAppStore } from "@/lib/store";
import type { PermissionKey } from "@/lib/permission-keys";

const lazyPage = (imp: () => Promise<{ default: unknown }>) =>
  lazy(imp as () => Promise<{ default: ComponentType }>);

// One lazy chunk per page. The import map lives in src/lib/route-imports.ts so
// nav prefetch (src/lib/route-prefetch.ts) asks for the exact same chunks.
const MAIN_PAGES: Record<string, ReturnType<typeof lazyPage>> = Object.fromEntries(
  Object.entries(ROUTE_PAGE_IMPORTS).map(([name, load]) => [name, lazyPage(load)]),
);

const BeaconDetailPage = lazyPage(() => import("@/pages/beacons/detail/BeaconDetailPage"));
const BeaconConfigPage = lazyPage(() => import("@/pages/beacons/detail/config/ConfigPage"));
const BeaconFilesPage = lazyPage(() => import("@/pages/beacons/detail/files/FilesPage"));
const BeaconPersistencePage = lazyPage(() => import("@/pages/beacons/detail/persistence/PersistencePage"));
const BeaconRemoteDesktopPage = lazyPage(() => import("@/pages/beacons/detail/remote-desktop/RemoteDesktopPage"));
const BeaconScreenPage = lazyPage(() => import("@/pages/beacons/detail/screen/ScreenPage"));
const BeaconShellPage = lazyPage(() => import("@/pages/beacons/detail/shell/ShellPage"));
const BeaconTokenPage = lazyPage(() => import("@/pages/beacons/detail/token/TokenPage"));
const BeaconTrafficPage = lazyPage(() => import("@/pages/beacons/detail/traffic/BeaconTrafficPage"));
const ListenerDetailPage = lazyPage(() => import("@/pages/listeners/detail/ListenerDetailPage"));

type MainRoute =
  | { path: string; comp: ReturnType<typeof lazyPage> }
  | { path: string; redirect: string };

const MAIN_ROUTES: MainRoute[] = [
  ...Object.keys(MAIN_PAGES).map((name) => ({ path: `/${name}`, comp: MAIN_PAGES[name] })),
  { path: "/beacons/:id", comp: BeaconDetailPage },
  { path: "/beacons/:id/config", comp: BeaconConfigPage },
  { path: "/beacons/:id/files", comp: BeaconFilesPage },
  { path: "/beacons/:id/persistence", comp: BeaconPersistencePage },
  { path: "/beacons/:id/remote-desktop", comp: BeaconRemoteDesktopPage },
  { path: "/beacons/:id/screen", comp: BeaconScreenPage },
  { path: "/beacons/:id/shell", comp: BeaconShellPage },
  { path: "/beacons/:id/token", comp: BeaconTokenPage },
  { path: "/beacons/:id/traffic", comp: BeaconTrafficPage },
  { path: "/listeners/:id", comp: ListenerDetailPage },
];

/** Route-local suspense: each lazy page shows the standard spinner while its
 *  chunk loads (replaces the single Root-level Suspense from the declarative
 *  router). */
/** zh dictionary fragments a route's page renders. Kept in one place so the
 *  page components do not each need a hook; a page not listed here keeps its
 *  zh keys in the base zh dictionary. At most two namespaces per page. */
function zhNamespacesFor(pathname: string): string[] {
  if (pathname === "/settings") return ["settings", "generate"];
  if (pathname === "/payload-generator") return ["generate", "listeners", "profiles"];
  if (pathname === "/listeners") return ["listeners", "generate", "dashboard"];
  if (pathname.startsWith("/listeners/")) return ["listeners"];
  if (pathname === "/ai") return ["ai"];
  if (pathname === "/credentials") return ["cred"];
  if (pathname === "/beacons") return ["agents", "generate", "topology"];
  if (pathname === "/post-exploitation") return ["agents"];
  if (pathname.startsWith("/beacons/")) {
    const rest = pathname.slice("/beacons/".length).split("/");
    if (rest.length >= 2) {
      const sub = rest[1];
      if (sub === "persistence") return ["agents", "generate"];
      if (["config", "files", "remote-desktop", "screen", "shell", "token", "traffic"].includes(sub)) {
        return ["agents"];
      }
    }
    return ["agents", "ai", "generate", "cred"];
  }
  if (pathname === "/dashboard") return ["dashboard", "listeners", "tasks"];
  if (pathname === "/events") return ["tasks", "ai"];
  if (pathname === "/bof") return ["bof"];
  if (pathname === "/loot") return ["agents"];
  if (pathname === "/pivoting") return ["pivoting"];
  if (pathname === "/opsec") return ["opsec"];
  if (pathname === "/infrastructure") return ["infra", "domain_fronting"];
  return [];
}

function PageZhGate({ children }: { children: ReactNode }) {
  const { pathname } = useLocation();
  const namespaces = zhNamespacesFor(pathname);
  // Fixed hook count across routes: the gate is reused while navigating.
  useZhFragment(namespaces[0] ?? "");
  useZhFragment(namespaces[1] ?? "");
  useZhFragment(namespaces[2] ?? "");
  useZhFragment(namespaces[3] ?? "");
  return <>{children}</>;
}

function withSuspense(node: ReactNode): ReactNode {
  return (
    <Suspense fallback={<PageSpinner />}>
      <PageZhGate>{node}</PageZhGate>
    </Suspense>
  );
}

function MainLayout() {
  useCurrentUserBootstrap();
  const authStatus = useAppStore((state) => state.authStatus);
  if (authStatus === "error") {
    return <I18nProvider><RouterErrorView /></I18nProvider>;
  }
  if (authStatus !== "ready") {
    return <I18nProvider><PageSpinner /></I18nProvider>;
  }
  return (
    <I18nProvider>
      {/* The socket belongs to the authenticated, authorization-ready shell. */}
      <WebSocketProvider>
        <AppLayout>
          <Outlet />
        </AppLayout>
        <DeferredToaster />
      </WebSocketProvider>
    </I18nProvider>
  );
}

/** Single-admin mode: no per-route permission restrictions. */
export function requiredPerms(pathname: string): PermissionKey[] | undefined {
  void pathname;
  return undefined;
}

function guard(name: string, Comp: ComponentType): ReactNode {
  return withSuspense(
    <RouteErrorBoundary routeKey={name}>
      <Comp />
    </RouteErrorBoundary>,
  );
}

/** Per-route crash isolation: a rendering error takes down only its own
 *  page (with retry), never the nav sidebar or sibling routes. resetKey on
 *  the live pathname also recovers same-pattern navigation
 *  (e.g. /beacons/1 -> /beacons/2). */
function RouteErrorBoundary({ routeKey, children }: { routeKey: string; children: ReactNode }) {
  const pathname = useLocation().pathname;
  return (
    <ErrorBoundary key={routeKey} resetKey={pathname}>
      {children}
    </ErrorBoundary>
  );
}

export const router = createBrowserRouter([
  {
    path: "/",
    // Single-exe desktop architecture: no account, no password, no server
    // picker. The console opens straight into the dashboard.
    element: <Navigate to="/dashboard" replace />,
    errorElement: <RouterErrorView />,
  },
  {
    path: "/connect",
    element: <Navigate to="/dashboard" replace />,
    errorElement: <RouterErrorView />,
  },
  {
    path: "/forbidden",
    element: withSuspense(<Forbidden />),
    errorElement: <RouterErrorView />,
  },
  {
    element: <MainLayout />,
    errorElement: <RouterErrorView />,
    children: [
      // Single route table: path -> lazy page or redirect target. Adding a
      // page means adding one entry here (plus its lazy import above) —
      // paths, guards and redirects can no longer drift apart.
      ...MAIN_ROUTES.map((r) => ("redirect" in r
        ? {
            path: r.path,
            element: <Navigate to={r.redirect} replace />,
            errorElement: <RouterErrorView />,
          }
        : {
            path: r.path,
            element: guard(r.path, r.comp),
            errorElement: <RouterErrorView />,
          })),
    ],
  },
  {
    path: "*",
    element: withSuspense(<NotFound />),
    errorElement: <RouterErrorView />,
  },
]);

// ── Route transitions: none ──────────────────────────────────────────────
// A desktop console needs instant page swaps. The View Transitions snapshot
// pass costs two extra composite layers and a 250ms slide, so navigation now
// opts out explicitly (viewTransition: false) and the CSS rules are gone.
const rawNavigate: typeof router.navigate = router.navigate.bind(router);

router.navigate = ((to: To | null | number, options?: Parameters<typeof rawNavigate>[1]) => {
  if (typeof to === "number") return rawNavigate(to);
  if (to === null) return rawNavigate(to, options);
  return rawNavigate(to, { ...options, viewTransition: false });
}) as typeof router.navigate;
