import { useCallback, useEffect, useState } from "react";
import { useNavigate } from "react-router-dom";
import { Shield, ShieldAlert, ShieldCheck, Server, Plus, Trash2, Plug, RefreshCw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Badge } from "@/components/ui/badge";
import { useI18n } from "@/lib/i18n";
import { api } from "@/lib/api";
import { paths } from "@/lib/api-paths";
import {
  connectProfile,
  deleteProfile,
  getDesktopPrefs,
  listProfiles,
  probeServer,
  saveProfile,
  setDesktopPrefs,
  type CertInfo,
  type DesktopPrefs,
  type ProfileView,
  type TLSMode,
} from "@/lib/desktopBridge";

interface FormState {
  id: string;
  name: string;
  url: string;
  tlsMode: TLSMode;
  certFingerprint: string;
  rememberPassword: boolean;
  password: string;
}

const EMPTY_FORM: FormState = {
  id: "",
  name: "",
  url: "https://127.0.0.1:8000",
  tlsMode: "pin",
  certFingerprint: "",
  rememberPassword: false,
  password: "",
};

export default function ConnectPage() {
  const navigate = useNavigate();
  const { locale } = useI18n();
  const zh = locale === "zh";

  const [profiles, setProfiles] = useState<ProfileView[]>([]);
  const [form, setForm] = useState<FormState>(EMPTY_FORM);
  const [probedCert, setProbedCert] = useState<CertInfo | null>(null);
  const [probeMsg, setProbeMsg] = useState<string>("");
  const [errorMsg, setErrorMsg] = useState<string>("");
  const [busy, setBusy] = useState(false);
  const [probing, setProbing] = useState(false);
  const [prefs, setPrefs] = useState<DesktopPrefs>({ minimizeToTray: false, notifyOnNewBeacon: true });

  const refreshProfiles = useCallback(async () => {
    const list = await listProfiles();
    setProfiles(list);
    if (list.length > 0 && !form.id && !form.name) {
      const first = list[0];
      setForm({
        id: first.id,
        name: first.name,
        url: first.url,
        tlsMode: first.tlsMode,
        certFingerprint: first.certFingerprint,
        rememberPassword: first.rememberPassword,
        password: "",
      });
    }
  }, [form.id, form.name]);

  useEffect(() => {
    void refreshProfiles();
    void getDesktopPrefs().then((p) => {
      if (p) setPrefs(p);
    });
  }, [refreshProfiles]);

  const selectProfile = (p: ProfileView) => {
    setErrorMsg("");
    setProbeMsg("");
    setProbedCert(null);
    setForm({
      id: p.id,
      name: p.name,
      url: p.url,
      tlsMode: p.tlsMode,
      certFingerprint: p.certFingerprint,
      rememberPassword: p.rememberPassword,
      password: "",
    });
  };

  const handleNew = () => {
    setErrorMsg("");
    setProbeMsg("");
    setProbedCert(null);
    setForm(EMPTY_FORM);
  };

  const handleProbe = async () => {
    setErrorMsg("");
    setProbeMsg("");
    setProbedCert(null);
    setProbing(true);
    try {
      const res = await probeServer(form.url);
      if (!res) {
        setErrorMsg(zh ? "仅 Windows 桌面端支持服务器探测" : "Server probing is only available in Windows desktop mode");
        return;
      }
      if (res.cert) {
        setProbedCert(res.cert);
      }
      if (res.error) {
        setErrorMsg(res.error);
      } else if (res.reachable) {
        setProbeMsg(
          zh
            ? `服务端可达 (HTTP ${res.status})${res.cert ? "，已获取 TLS 证书指纹" : "（明文 HTTP）"}`
            : `Server reachable (HTTP ${res.status})${res.cert ? " — TLS certificate inspected" : " (plain HTTP)"}`,
        );
      } else {
        setErrorMsg(zh ? `服务端响应异常 (HTTP ${res.status})` : `Unexpected server response (HTTP ${res.status})`);
      }
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : String(err));
    } finally {
      setProbing(false);
    }
  };

  const handleTrustProbedCert = () => {
    if (!probedCert) return;
    setForm((prev) => ({
      ...prev,
      tlsMode: "pin",
      certFingerprint: probedCert.fingerprint,
    }));
    setProbeMsg(zh ? "已信任并填入 SHA-256 指纹" : "SHA-256 fingerprint pinned to profile");
  };

  const handleSave = async (): Promise<ProfileView | null> => {
    setErrorMsg("");
    const saved = await saveProfile({
      id: form.id,
      name: form.name,
      url: form.url,
      tlsMode: form.tlsMode,
      certFingerprint: form.certFingerprint,
      rememberPassword: form.rememberPassword,
      password: form.password,
    });
    if (!saved) {
      setErrorMsg(zh ? "保存配置失败" : "Failed to save server profile");
      return null;
    }
    setForm((prev) => ({ ...prev, id: saved.id }));
    await refreshProfiles();
    return saved;
  };

  const handleDelete = async (id: string) => {
    await deleteProfile(id);
    if (form.id === id) {
      setForm(EMPTY_FORM);
    }
    await refreshProfiles();
  };

  const handleConnect = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrorMsg("");
    setBusy(true);
    try {
      const saved = await handleSave();
      if (!saved) return;

      const status = await connectProfile(saved.id, form.password);
      if (!status?.state.connected) {
        setErrorMsg(zh ? "连接 Teamserver 失败" : "Failed to connect to Teamserver");
        return;
      }
      if (status.passwordDecryptError && !form.password) {
        setErrorMsg(
          zh
            ? "已保存的 DPAPI 密码无法解密，请重新输入管理员密码"
            : "Saved DPAPI password could not be decrypted; please re-enter the admin password",
        );
        return;
      }

      const passwordToUse = form.password || status.savedPassword || "";
      if (!passwordToUse) {
        setErrorMsg(zh ? "请输入管理员密码" : "Please enter the admin password");
        return;
      }

      await api.post(paths.auth.login, { username: "admin", password: passwordToUse, remember_me: form.rememberPassword ? "on" : "" });
      navigate("/dashboard", { replace: true });
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  const togglePref = async (key: keyof DesktopPrefs) => {
    const next = { ...prefs, [key]: !prefs[key] };
    setPrefs(next);
    await setDesktopPrefs(next);
  };

  const tlsBadge = (mode: TLSMode) => {
    if (mode === "pin") return <Badge variant="secondary"><ShieldCheck className="mr-1 size-3" />TOFU</Badge>;
    if (mode === "system") return <Badge variant="outline"><Shield className="mr-1 size-3" />CA</Badge>;
    return <Badge variant="destructive"><ShieldAlert className="mr-1 size-3" />Insecure</Badge>;
  };

  return (
    <div className="min-h-screen bg-background text-foreground flex items-center justify-center p-6">
      <div className="w-full max-w-4xl grid grid-cols-1 md:grid-cols-12 gap-6">
        <Card className="md:col-span-5">
          <CardHeader className="flex flex-row items-center justify-between gap-2">
            <div>
              <CardTitle className="text-base flex items-center gap-2">
                <Server className="size-4 text-primary" />
                {zh ? "Teamserver 列表" : "Teamservers"}
              </CardTitle>
              <CardDescription>
                {zh ? "选择或新增远程 / 本机服务端" : "Select or add a remote or local Teamserver"}
              </CardDescription>
            </div>
            <Button type="button" variant="outline" size="sm" onClick={handleNew} aria-label={zh ? "新建服务器" : "New server"}>
              <Plus className="size-4" />
            </Button>
          </CardHeader>
          <CardContent className="space-y-2">
            {profiles.length === 0 ? (
              <p className="text-sm text-muted-foreground py-6 text-center">
                {zh ? "尚未保存任何 Teamserver，请在右侧新建连接。" : "No saved Teamservers yet. Create one on the right."}
              </p>
            ) : (
              profiles.map((p) => (
                <div
                  key={p.id}
                  className={`flex items-center justify-between rounded-md border p-3 transition-colors ${
                    form.id === p.id ? "border-primary bg-primary/5" : "border-border hover:bg-muted/40"
                  }`}
                >
                  <button
                    type="button"
                    onClick={() => selectProfile(p)}
                    className="flex-1 text-left min-w-0"
                  >
                    <div className="flex items-center gap-2">
                      <span className="font-medium text-sm truncate">{p.name}</span>
                      {tlsBadge(p.tlsMode)}
                    </div>
                    <div className="text-xs text-muted-foreground truncate mt-1">{p.url}</div>
                  </button>
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() => void handleDelete(p.id)}
                    aria-label={zh ? `删除 ${p.name}` : `Delete ${p.name}`}
                  >
                    <Trash2 className="size-4 text-muted-foreground" />
                  </Button>
                </div>
              ))
            )}

            <div className="pt-4 border-t border-border space-y-2 text-xs text-muted-foreground">
              <label className="flex items-center gap-2 cursor-pointer">
                <input
                  type="checkbox"
                  checked={prefs.minimizeToTray}
                  onChange={() => void togglePref("minimizeToTray")}
                />
                <span>{zh ? "关闭窗口时最小化到系统托盘" : "Minimize to system tray on close"}</span>
              </label>
              <label className="flex items-center gap-2 cursor-pointer">
                <input
                  type="checkbox"
                  checked={prefs.notifyOnNewBeacon}
                  onChange={() => void togglePref("notifyOnNewBeacon")}
                />
                <span>{zh ? "新 Beacon 上线时推送 Windows 通知" : "Windows notification on new Beacon"}</span>
              </label>
            </div>
          </CardContent>
        </Card>

        <Card className="md:col-span-7">
          <CardHeader>
            <CardTitle className="text-base flex items-center gap-2">
              <Plug className="size-4 text-primary" />
              {zh ? "连接到 Sovereign Teamserver" : "Connect to Sovereign Teamserver"}
            </CardTitle>
            <CardDescription>
              {zh ? "Windows 桌面客户端 · 单兵 admin 模式" : "Windows Desktop Client · Single-Operator Admin"}
            </CardDescription>
          </CardHeader>
          <CardContent>
            <form onSubmit={handleConnect} className="space-y-4">
              <div className="space-y-1.5">
                <Label htmlFor="profile-name">{zh ? "配置名称" : "Profile Name"}</Label>
                <Input
                  id="profile-name"
                  value={form.name}
                  onChange={(e) => setForm({ ...form, name: e.target.value })}
                  placeholder={zh ? "例如：香港 VPS-01" : "e.g. Prod VPS-01"}
                  required
                />
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="profile-url">{zh ? "Teamserver 地址" : "Teamserver URL"}</Label>
                <div className="flex gap-2">
                  <Input
                    id="profile-url"
                    value={form.url}
                    onChange={(e) => setForm({ ...form, url: e.target.value })}
                    placeholder="https://203.0.113.10:8000"
                    required
                  />
                  <Button type="button" variant="outline" onClick={() => void handleProbe()} disabled={probing}>
                    <RefreshCw className={`mr-1.5 size-4 ${probing ? "animate-spin" : ""}`} />
                    {zh ? "探测" : "Probe"}
                  </Button>
                </div>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div className="space-y-1.5">
                  <Label htmlFor="tls-mode">{zh ? "TLS 验证策略" : "TLS Policy"}</Label>
                  <select
                    id="tls-mode"
                    value={form.tlsMode}
                    onChange={(e) => setForm({ ...form, tlsMode: e.target.value as TLSMode })}
                    className="w-full h-9 rounded-md border border-input bg-background px-3 text-sm"
                  >
                    <option value="pin">{zh ? "指纹钉扎 (TOFU 推荐)" : "Pinned SHA-256 (TOFU)"}</option>
                    <option value="system">{zh ? "系统 CA 证书" : "System CA"}</option>
                    <option value="insecure">{zh ? "跳过验证 (仅实验环境)" : "Skip Verify (Lab only)"}</option>
                  </select>
                </div>

                {form.tlsMode === "pin" && (
                  <div className="space-y-1.5">
                    <Label htmlFor="cert-fp">{zh ? "证书 SHA-256 指纹" : "SHA-256 Fingerprint"}</Label>
                    <Input
                      id="cert-fp"
                      value={form.certFingerprint}
                      onChange={(e) => setForm({ ...form, certFingerprint: e.target.value })}
                      placeholder="AA:BB:CC:..."
                      className="font-mono text-xs"
                    />
                  </div>
                )}
              </div>

              {probedCert && (
                <div className="rounded-md border border-border bg-muted/40 p-3 space-y-2 text-xs">
                  <div className="font-medium">{zh ? "检测到远端 TLS 证书" : "Remote TLS Certificate"}</div>
                  <div className="font-mono break-all text-muted-foreground">{probedCert.fingerprint}</div>
                  <div className="text-muted-foreground">
                    {probedCert.subject} · {probedCert.notAfter}
                  </div>
                  <Button type="button" size="sm" variant="secondary" onClick={handleTrustProbedCert}>
                    {zh ? "信任并钉扎此指纹" : "Trust & Pin Fingerprint"}
                  </Button>
                </div>
              )}

              <div className="space-y-1.5">
                <Label htmlFor="admin-password">{zh ? "管理员密码 (admin)" : "Admin Password"}</Label>
                <Input
                  id="admin-password"
                  type="password"
                  value={form.password}
                  onChange={(e) => setForm({ ...form, password: e.target.value })}
                  placeholder={form.rememberPassword ? (zh ? "留空则使用 DPAPI 已保存密码" : "Leave blank to use saved DPAPI password") : ""}
                />
                <label className="flex items-center gap-2 text-xs text-muted-foreground cursor-pointer pt-1">
                  <input
                    type="checkbox"
                    checked={form.rememberPassword}
                    onChange={(e) => setForm({ ...form, rememberPassword: e.target.checked })}
                  />
                  <span>{zh ? "使用 Windows DPAPI 加密记住密码" : "Remember password (encrypted via Windows DPAPI)"}</span>
                </label>
              </div>

              {probeMsg && <p className="text-xs text-primary">{probeMsg}</p>}
              {errorMsg && <p className="text-xs text-destructive" role="alert">{errorMsg}</p>}

              <div className="flex items-center justify-end gap-2 pt-2">
                <Button type="button" variant="outline" onClick={() => void handleSave()} disabled={busy}>
                  {zh ? "仅保存" : "Save"}
                </Button>
                <Button type="submit" disabled={busy}>
                  {busy ? (zh ? "正在连接..." : "Connecting...") : (zh ? "连接并登录" : "Connect & Sign In")}
                </Button>
              </div>
            </form>
          </CardContent>
        </Card>
      </div>
    </div>
  );
}
