import { afterEach, describe, expect, it, vi } from "vitest";
import {
  clearDesktopProxyBaseURL,
  getConnectionState,
  getDesktopPrefs,
  getDesktopProxyBaseURL,
  getDesktopProxyToken,
  isDesktop,
  notifyDesktop,
  saveDesktopFile,
  setDesktopPrefs,
} from "./desktopBridge";

type MockWindow = Window & {
  go?: {
    main?: {
      App?: Record<string, unknown>;
    };
  };
};

describe("desktopBridge", () => {
  afterEach(() => {
    delete (window as MockWindow).go;
    clearDesktopProxyBaseURL();
    vi.restoreAllMocks();
  });

  it("degrades safely when Wails runtime is absent", async () => {
    expect(isDesktop()).toBe(false);
    expect(getDesktopProxyBaseURL()).toBe("");
    expect(getDesktopProxyToken()).toBe("");
    await expect(saveDesktopFile("report.txt", "aGVsbG8=")).resolves.toBeNull();
    await expect(getConnectionState()).resolves.toBeNull();
    await expect(getDesktopPrefs()).resolves.toBeNull();
    await expect(notifyDesktop("Title", "Body")).resolves.toBeUndefined();
    await expect(setDesktopPrefs({ minimizeToTray: true, notifyOnNewBeacon: false })).resolves.toBeUndefined();
  });

  it("delegates to window.go.main.App when running inside Wails", async () => {
    const SaveFile = vi.fn().mockResolvedValue("C:\\Users\\op\\Desktop\\loot.zip");
    const GetConnectionState = vi.fn().mockResolvedValue({
      connected: true,
      profileId: "local",
      profileName: "Local Teamserver",
      serverUrl: "http://127.0.0.1:8000",
      tlsMode: "insecure",
      proxyBaseUrl: "http://127.0.0.1:54321",
      proxyToken: "tok-123",
    });
    const Notify = vi.fn().mockResolvedValue(undefined);

    (window as MockWindow).go = {
      main: {
        App: {
          SaveFile,
          GetConnectionState,
          Notify,
        },
      },
    };

    expect(isDesktop()).toBe(true);
    const saved = await saveDesktopFile("loot.zip", "UEs=");
    expect(saved).toBe("C:\\Users\\op\\Desktop\\loot.zip");
    expect(SaveFile).toHaveBeenCalledWith("loot.zip", "UEs=");

    const state = await getConnectionState();
    expect(state?.connected).toBe(true);
    expect(getDesktopProxyBaseURL()).toBe("http://127.0.0.1:54321");
    expect(getDesktopProxyToken()).toBe("tok-123");

    await notifyDesktop("New Beacon", "HOST01");
    expect(Notify).toHaveBeenCalledWith("New Beacon", "HOST01");

    clearDesktopProxyBaseURL();
    expect(getDesktopProxyBaseURL()).toBe("");
    expect(getDesktopProxyToken()).toBe("");
  });
});
