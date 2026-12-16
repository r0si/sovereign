import { api } from "./api";
import { paths } from "./api-paths";
import { clearDesktopProxyBaseURL, disconnectServer } from "./desktopBridge";

/** Clear the local desktop session and return to the server connection screen. */
export async function signOutAndDisconnect(): Promise<boolean> {
  let ok = true;
  try {
    await api.post(paths.auth.logout);
  } catch {
    ok = false; // the server session may already be gone
  }
  clearDesktopProxyBaseURL();
  try {
    await disconnectServer();
  } catch {
    ok = false;
  }
  window.location.replace("/connect");
  return ok;
}

/** A 401 means the session is gone; drop the proxy and force re-authentication. */
export function expireAndDisconnect(): void {
  clearDesktopProxyBaseURL();
  void disconnectServer()
    .catch(() => { /* proxy teardown is best-effort */ })
    .finally(() => {
      window.location.replace("/connect?expired=1");
    });
}
