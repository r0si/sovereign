interface ConnectionState {
  connected: boolean;
  profileId: string;
  profileName: string;
  serverUrl: string;
  tlsMode: string;
  proxyBaseUrl: string;
  proxyToken?: string;
}

interface DesktopPrefs {
  minimizeToTray: boolean;
  notifyOnNewBeacon: boolean;
}

interface WailsAppBindings {
  GetConnectionState?: () => Promise<ConnectionState>;
  SaveFile?: (defaultName: string, dataBase64: string) => Promise<string>;
  Notify?: (title: string, body: string) => Promise<void>;
  GetDesktopPrefs?: () => Promise<DesktopPrefs>;
  SetDesktopPrefs?: (prefs: DesktopPrefs) => Promise<void>;
}

type DesktopWindow = Window & {
  go?: {
    main?: {
      App?: WailsAppBindings;
    };
  };
};

let cachedProxyBaseURL = "";
let cachedProxyToken = "";

function getApp(): WailsAppBindings | null {
  if (typeof window === "undefined") return null;
  const app = (window as DesktopWindow).go?.main?.App;
  return app ?? null;
}

/** True when running inside the Windows Wails desktop shell. */
export function isDesktop(): boolean {
  return getApp() !== null;
}

/** Cached loopback proxy base URL (http://127.0.0.1:<port>) for WebSocket Upgrade. */
export function getDesktopProxyBaseURL(): string {
  return cachedProxyBaseURL;
}

export function clearDesktopProxyBaseURL(): void {
  cachedProxyBaseURL = "";
  cachedProxyToken = "";
}

export function getDesktopProxyToken(): string {
  return cachedProxyToken;
}

export async function getConnectionState(): Promise<ConnectionState | null> {
  const app = getApp();
  if (!app?.GetConnectionState) return null;
  const state = await app.GetConnectionState();
  if (state?.proxyBaseUrl) {
    cachedProxyBaseURL = state.proxyBaseUrl;
  }
  if (state?.proxyToken) {
    cachedProxyToken = state.proxyToken;
  }
  return state;
}

export async function saveDesktopFile(defaultName: string, dataBase64: string): Promise<string | null> {
  const app = getApp();
  if (!app?.SaveFile) return null;
  return app.SaveFile(defaultName, dataBase64);
}

export async function notifyDesktop(title: string, body: string): Promise<void> {
  const app = getApp();
  if (!app?.Notify) return;
  await app.Notify(title, body);
}

export async function getDesktopPrefs(): Promise<DesktopPrefs | null> {
  const app = getApp();
  if (!app?.GetDesktopPrefs) return null;
  return app.GetDesktopPrefs();
}

export async function setDesktopPrefs(prefs: DesktopPrefs): Promise<void> {
  const app = getApp();
  if (!app?.SetDesktopPrefs) return;
  await app.SetDesktopPrefs(prefs);
}
