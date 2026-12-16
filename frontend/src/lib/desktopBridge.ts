export type TLSMode = "system" | "pin" | "insecure";

export interface CertInfo {
  fingerprint: string;
  subject: string;
  issuer: string;
  notBefore: string;
  notAfter: string;
}

export interface ProfileView {
  id: string;
  name: string;
  url: string;
  tlsMode: TLSMode;
  certFingerprint: string;
  rememberPassword: boolean;
  hasSavedPassword: boolean;
  lastConnectedAt: string;
}

export interface ProfileInput {
  id?: string;
  name: string;
  url: string;
  tlsMode: TLSMode;
  certFingerprint: string;
  rememberPassword: boolean;
  password: string;
}

export interface ProbeResult {
  reachable: boolean;
  status: number;
  cert?: CertInfo;
  error?: string;
}

export interface ConnectionState {
  connected: boolean;
  profileId: string;
  profileName: string;
  serverUrl: string;
  tlsMode: string;
  proxyBaseUrl: string;
  proxyToken?: string;
}

export interface ConnectStatus {
  state: ConnectionState;
  savedPassword?: string;
  passwordDecryptError?: boolean;
}

export interface DesktopPrefs {
  minimizeToTray: boolean;
  notifyOnNewBeacon: boolean;
}

interface WailsAppBindings {
  ListProfiles?: () => Promise<ProfileView[]>;
  SaveProfile?: (input: ProfileInput) => Promise<ProfileView>;
  DeleteProfile?: (id: string) => Promise<void>;
  ProbeServer?: (rawURL: string) => Promise<ProbeResult>;
  ConnectProfile?: (id: string, passwordOverride: string) => Promise<ConnectStatus>;
  Disconnect?: () => Promise<void>;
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

export async function listProfiles(): Promise<ProfileView[]> {
  const app = getApp();
  if (!app?.ListProfiles) return [];
  const list = await app.ListProfiles();
  return Array.isArray(list) ? list : [];
}

export async function saveProfile(input: ProfileInput): Promise<ProfileView | null> {
  const app = getApp();
  if (!app?.SaveProfile) return null;
  return app.SaveProfile({
    id: input.id ?? "",
    name: input.name,
    url: input.url,
    tlsMode: input.tlsMode,
    certFingerprint: input.certFingerprint,
    rememberPassword: input.rememberPassword,
    password: input.password,
  });
}

export async function deleteProfile(id: string): Promise<void> {
  const app = getApp();
  if (!app?.DeleteProfile) return;
  await app.DeleteProfile(id);
}

export async function probeServer(rawURL: string): Promise<ProbeResult | null> {
  const app = getApp();
  if (!app?.ProbeServer) return null;
  return app.ProbeServer(rawURL);
}

export async function connectProfile(id: string, passwordOverride = ""): Promise<ConnectStatus | null> {
  const app = getApp();
  if (!app?.ConnectProfile) return null;
  const res = await app.ConnectProfile(id, passwordOverride);
  if (res?.state?.proxyBaseUrl) {
    cachedProxyBaseURL = res.state.proxyBaseUrl;
  }
  if (res?.state?.proxyToken) {
    cachedProxyToken = res.state.proxyToken;
  }
  return res;
}

export async function disconnectServer(): Promise<void> {
  const app = getApp();
  try {
    if (app?.Disconnect) await app.Disconnect();
  } finally {
    clearDesktopProxyBaseURL();
  }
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
