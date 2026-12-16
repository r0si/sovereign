import { afterEach, describe, expect, it, vi } from "vitest";
import {
  clearDesktopProxyBaseURL,
  connectProfile,
  deleteProfile,
  disconnectServer,
  getConnectionState,
  getDesktopPrefs,
  getDesktopProxyBaseURL,
  isDesktop,
  listProfiles,
  notifyDesktop,
  probeServer,
  saveDesktopFile,
  saveProfile,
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
    await expect(listProfiles()).resolves.toEqual([]);
    await expect(saveDesktopFile("report.txt", "aGVsbG8=")).resolves.toBeNull();
    await expect(getConnectionState()).resolves.toBeNull();
    await expect(getDesktopPrefs()).resolves.toBeNull();
    await expect(notifyDesktop("Title", "Body")).resolves.toBeUndefined();
    await expect(disconnectServer()).resolves.toBeUndefined();
    await expect(deleteProfile("id")).resolves.toBeUndefined();
    await expect(setDesktopPrefs({ minimizeToTray: true, notifyOnNewBeacon: false })).resolves.toBeUndefined();
    await expect(probeServer("https://127.0.0.1:8000")).resolves.toBeNull();
    await expect(
      saveProfile({ name: "x", url: "https://127.0.0.1:8000", tlsMode: "pin", certFingerprint: "", rememberPassword: false, password: "" }),
    ).resolves.toBeNull();
    await expect(connectProfile("id")).resolves.toBeNull();
  });

  it("delegates to window.go.main.App when running inside Wails", async () => {
    const SaveFile = vi.fn().mockResolvedValue("C:\\Users\\op\\Desktop\\loot.zip");
    const ConnectProfile = vi.fn().mockResolvedValue({
      state: {
        connected: true,
        profileId: "p1",
        profileName: "VPS-1",
        serverUrl: "https://10.0.0.1:8000",
        tlsMode: "pin",
        proxyBaseUrl: "http://127.0.0.1:54321",
      },
      savedPassword: "pw",
    });
    const Disconnect = vi.fn().mockResolvedValue(undefined);
    const Notify = vi.fn().mockResolvedValue(undefined);

    (window as MockWindow).go = {
      main: {
        App: {
          SaveFile,
          ConnectProfile,
          Disconnect,
          Notify,
        },
      },
    };

    expect(isDesktop()).toBe(true);
    const saved = await saveDesktopFile("loot.zip", "UEs=");
    expect(saved).toBe("C:\\Users\\op\\Desktop\\loot.zip");
    expect(SaveFile).toHaveBeenCalledWith("loot.zip", "UEs=");

    const res = await connectProfile("p1", "");
    expect(res?.state.connected).toBe(true);
    expect(getDesktopProxyBaseURL()).toBe("http://127.0.0.1:54321");

    await notifyDesktop("New Beacon", "HOST01");
    expect(Notify).toHaveBeenCalledWith("New Beacon", "HOST01");

    await disconnectServer();
    expect(Disconnect).toHaveBeenCalledTimes(1);
    expect(getDesktopProxyBaseURL()).toBe("");
  });
});
