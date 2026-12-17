
import { useEffect, useRef, lazy, Suspense } from "react";
import ScrollToTop from "@/components/ScrollToTop";
import GlobalInteractDock from "@/components/GlobalInteractDock";
import TelemetryCollector from "@/components/TelemetryCollector";
import RateLimitBanner from "@/components/RateLimitBanner";
import NetworkStatusBanner from "@/components/NetworkStatusBanner";
import WsOutboxToast from "@/components/WsOutboxToast";

// The shell chrome is lazy: Sidebar is needed only inside the authenticated
// layout, but a static import put it in the entry graph that the pre-auth
// screen also downloads. Fixed-size placeholders reserve their space so the
// page content does not shift while the chunk arrives.
const Sidebar = lazy(() => import("@/components/Sidebar"));

// On-demand shell UI is lazy: these used to be static imports in the entry,
// so every page downloaded them before first paint. They are fetched
// immediately after the layout mounts, in parallel, and render through their
// null Suspense fallback.
const UpdateBanner = lazy(() => import("@/components/UpdateBanner"));
const UpdateDialog = lazy(() =>
  import("@/components/UpdateDialog").then((m) => ({ default: m.UpdateDialog })),
);
const AgentStatusBanner = lazy(() => import("@/components/AgentStatusBanner"));
import { useLocation } from "react-router-dom";
import { useAppStore, selectSidebarWidth } from "@/lib/store";
import { useI18n } from "@/lib/i18n";
import { getPageTitleKey } from "@/lib/navigation";

import { isFlushPath } from "@/lib/layout";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { Menu } from "lucide-react";
import { PageSpinner } from "@/components/ui/spinner";

export default function AppLayout({ children }: { children: React.ReactNode }) {
  const { pathname } = useLocation();
  const { t, ready } = useI18n();
  const isMobile = useAppStore((s) => s.isMobile);
  const setIsMobile = useAppStore((s) => s.setIsMobile);
  const setMobileMenuOpen = useAppStore((s) => s.setMobileMenuOpen);

  const sidebarWidth = useAppStore(selectSidebarWidth);
  const flush = isFlushPath(pathname);

  const prevWidthRef = useRef<number>(typeof window !== "undefined" ? window.innerWidth : 1920);

  useEffect(() => {
    const check = () => {
      const w = window.innerWidth;
      const mobile = w < 1024;
      setIsMobile(mobile);
      // Entering the 1024–1280 compact band: default-collapse the sidebar so
      // narrow laptops get full content width. Leaving the band never fights
      // the operator's explicit toggle (only the crossing triggers it).
      if (!mobile && w < 1280 && prevWidthRef.current >= 1280) {
        useAppStore.setState({ sidebarCollapsed: true });
      }
      prevWidthRef.current = w;
    };
    check();
    window.addEventListener("resize", check, { passive: true });
    return () => window.removeEventListener("resize", check);
  }, [setIsMobile]);

  // Desktop console: warming three route chunks at idle adds a burst of JS
  // fetch/parse on startup. Hover/focus prefetch in the sidebar covers the
  // operator's actual next page instead.

  useEffect(() => {
    if (isMobile) useAppStore.setState({ sidebarCollapsed: true });
  }, [isMobile]);

  useEffect(() => {
    setMobileMenuOpen(false);
  }, [pathname, setMobileMenuOpen]);

  // Hover/focus prefetch in the sidebar warms the next page on demand.

  // Per-page document.title derived from the route's nav label.
  useEffect(() => {
    if (!pathname) return;
    const titleKey = getPageTitleKey(pathname);
    if (!titleKey) return;
    document.title = `${t(titleKey)} — Sovereign`;
  }, [pathname, t]);

  return (
    <div className="flex h-screen overflow-hidden bg-background supports-[height:100dvh]:h-[100dvh]">
      {/* Skip to content link (WCAG 2.4.1) */}
      <a
        href="#main-content"
        className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-(--z-skip-link) focus:bg-primary focus:text-primary-foreground focus:px-4 focus:py-2 focus:rounded-lg focus:text-sm focus:font-medium focus:shadow-lg focus:outline-none"
      >
        {t("a11y.skip_to_content")}
      </a>
      <Suspense
        fallback={
          <div
            aria-hidden="true"
            className="hidden shrink-0 md:block"
            style={{ width: sidebarWidth }}
          />
        }
      >
        <Sidebar />
      </Suspense>

      <div
        className="flex flex-col flex-1 min-w-0 min-h-0 transition-[margin] duration-100 ease-in-out"
        style={{ marginLeft: isMobile ? 0 : sidebarWidth }}
      >
        {isMobile && (
          <div className="flex h-11 shrink-0 items-center gap-2 border-b border-border/60 bg-card px-2 lg:hidden">
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              onClick={() => setMobileMenuOpen(true)}
              aria-label={t("common.toggle_menu")}
            >
              <Menu className="size-4" />
            </Button>
            <span className="text-xs font-semibold text-foreground">Sovereign</span>
          </div>
        )}
        <main
          id="main-content"
          tabIndex={-1}
          className={cn(
            "relative flex min-h-0 flex-1 flex-col bg-background/80 focus:outline-none",
            flush ? "overflow-hidden" : "overflow-y-auto scroll-smooth",
          )}
        >
          <div
            className={cn(
              "mx-auto flex w-full min-h-0 flex-col",
              flush
                ? "max-w-none flex-1 px-0 py-0"
                // The shell owns the page padding; the content width belongs to
                // PageContainer (standard / wide / workspace). Two nested
                // max-widths used to clamp the same value twice.
                : "gap-(--page-gap) px-(--page-pad-x) py-(--page-pad-y)",
            )}
          >
            {!flush && (
              <Suspense fallback={null}>
                <UpdateBanner />
                <UpdateDialog />
                <AgentStatusBanner />
              </Suspense>
            )}
            <div className={cn(flush && "flex min-h-0 flex-1 flex-col")}>
              {/* The full en dictionary is a separate chunk in production; hold
                  the routed page until it arrives so no raw key can flash. The
                  shell above already rendered from the synchronous bootstrap
                  slice. */}
              {ready ? children : <PageSpinner />}
            </div>
          </div>
        </main>
        <GlobalInteractDock />
      </div>

      <ScrollToTop />
      <TelemetryCollector />
      {/* Session/link banners live inside the authenticated shell: they need
          the full dictionary and have nothing to say on the login page. */}
      <RateLimitBanner />
      <NetworkStatusBanner />
      <WsOutboxToast />
    </div>
  );
}
