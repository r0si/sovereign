import { useEffect } from "react";
import { recordClientError } from "@/lib/telemetry";

/**
 * Feeds the local telemetry ring buffer from uncaught window errors / promise
 * rejections. Nothing leaves the browser.
 *
 * Desktop console: the Web Vitals (web-vitals chunk + layout-shift observers)
 * part was removed; error capture is what earns its keep on a desktop client.
 *
 * Mounted in AppLayout. Ref-counted so StrictMode double-mount overlap keeps
 * listeners registered exactly while at least one instance is mounted.
 */
let collectorRefs = 0;
let collectorHandlers: { onError: (e: ErrorEvent) => void; onRejection: (e: PromiseRejectionEvent) => void } | null = null;

export default function TelemetryCollector() {
  useEffect(() => {
    // Ref-counted: a second instance (StrictMode double-mount, or the
    // login+app overlap during route transition) must not double-register
    // window listeners and double-count every error — and unmount order
    // must not strand the survivor unprotected.
    collectorRefs += 1;
    if (!collectorHandlers) {
      const onError = (e: ErrorEvent) => recordClientError("window.error", e.message || e.filename || "unknown");
      const onRejection = (e: PromiseRejectionEvent) => {
        const reason = e.reason instanceof Error ? e.reason.message : String(e.reason ?? "unknown");
        recordClientError("unhandledrejection", reason);
      };
      window.addEventListener("error", onError);
      window.addEventListener("unhandledrejection", onRejection);
      collectorHandlers = { onError, onRejection };
    }
    return () => {
      collectorRefs -= 1;
      // Any instance's cleanup can release: handlers live at module level
      // so unmount order never strands (or leaks) the registration.
      if (collectorRefs <= 0) {
        collectorRefs = 0;
        if (collectorHandlers) {
          window.removeEventListener("error", collectorHandlers.onError);
          window.removeEventListener("unhandledrejection", collectorHandlers.onRejection);
          collectorHandlers = null;
        }
      }
    };
  }, []);

  return null;
}
