import { useState } from "react";
import { api } from "@/lib/api";
import { paths } from "@/lib/api-paths";
import { useApiResource } from "@/lib/hooks/useApiResource";
import { useConfirm } from "@/lib/hooks/useConfirm";
import { useErrorToast } from "@/lib/hooks/useErrorToast";
import { useMutation } from "@/lib/hooks/useMutation";
import { POLL } from "@/lib/polling";
import { EmptyState } from "@/components/ui/empty-state";
import { FieldError } from "@/components/ui/field-error";
import { PageContainer } from "@/components/ui/page-container";
import { ErrorState } from "@/components/ui/error-state";
import { Spinner } from "@/components/ui/spinner";
import { toast } from "sonner";
import { Card } from "@/components/ui/card";
import { SectionCard } from "@/components/ui/section-card";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Bell, Link2, Mail, MessageCircle, Plug, Power, RefreshCw, Shield, Send, Trash2 } from "lucide-react";
import { useI18n } from "@/lib/i18n";

interface Integration {
  id?: number;
  type: string;
  name: string;
  enabled: boolean;
  endpoint: string;
  event_count: number;
  last_trigger: string;
  status: string;
  configured?: boolean;
  readonly?: boolean;
}

export default function IntegrationsPage({ embedded = false }: { embedded?: boolean } = {}) {
  const { t } = useI18n();
  const { toastError } = useErrorToast();
  const { confirm, modal } = useConfirm();
  const [testResult, setTestResult] = useState("");

  const [formType, setFormType] = useState("slack");
  const [formName, setFormName] = useState("");
  const [formUrl, setFormUrl] = useState("");
  const [formSecret, setFormSecret] = useState("");
  const [formTo, setFormTo] = useState("");
  const [formSMTPHost, setFormSMTPHost] = useState("");
  const [formSMTPPort, setFormSMTPPort] = useState("587");
  const [formSMTPUser, setFormSMTPUser] = useState("");
  const [formSMTPPass, setFormSMTPPass] = useState("");
  const [formFrom, setFormFrom] = useState("");
  const [formErrors, setFormErrors] = useState<{ name?: string; url?: string; smtp?: string }>({});

  const { data, loading, error, refresh: fetchIntegrations } = useApiResource<{ integrations?: Integration[] }>({
    fetcher: async () => {
      const data = await api.get<{ integrations?: Integration[] }>("/integrations");
      return data;
    },
    toastThrottleMs: POLL.toastThrottle,
    errorMessage: t("integrations.load_failed"),
  });
  const integrations = data?.integrations ?? [];

  function resetForm() {
    setFormName("");
    setFormUrl("");
    setFormSecret("");
    setFormTo("");
    setFormSMTPHost("");
    setFormSMTPPort("587");
    setFormSMTPUser("");
    setFormSMTPPass("");
    setFormFrom("");
    setFormErrors({});
  }

  const { mutate: runSave, isPending: saving } = useMutation({
    fn: async () => {
      await api.postJson(paths.integrations.list, {
        type: formType,
        name: formName.trim(),
        url: formUrl,
        secret: formSecret,
        to: formTo,
        smtp_host: formSMTPHost,
        smtp_port: parseInt(formSMTPPort) || 587,
        smtp_user: formSMTPUser,
        smtp_pass: formSMTPPass,
        from: formFrom,
        enabled: true,
        event_type: "all",
      });
    },
    onSuccess: () => {
      toast.success(t("integrations.toast.saved"));
      resetForm();
      fetchIntegrations();
    },
    onError: (e) => toastError(e, "integrations.toast.save_failed"),
  });

  async function saveIntegration() {
    const errors: { name?: string; url?: string; smtp?: string } = {};
    if (!formName.trim()) errors.name = t("integrations.name_required");
    if (formType !== "email" && !formUrl.trim()) errors.url = t("integrations.url_required");
    if (formType === "email") {
      const port = parseInt(formSMTPPort, 10);
      if (!formSMTPHost.trim() || !port || port < 1 || port > 65535) {
        errors.smtp = t("integrations.err_smtp_invalid");
      }
    }
    setFormErrors(errors);
    if (Object.keys(errors).length > 0) return;
    await runSave();
  }

  async function toggleIntegration(id?: number) {
    if (!id) return;
    try {
      await api.postJson(paths.integrations.toggle(id), {});
      fetchIntegrations();
    } catch (e) {
      toastError(e, "integrations.toast.toggle_failed");
    }
  }

  async function deleteIntegration(id?: number) {
    if (!id) return;
    const ok = await confirm({ title: t("integrations.delete_title"), message: t("integrations.delete_confirm"), danger: true });
    if (!ok) return;
    try {
      await api.del(paths.integrations.one(id));
      toast.success(t("integrations.toast.deleted"));
      fetchIntegrations();
    } catch (e) {
      toastError(e, "integrations.toast.delete_failed");
    }
  }

  const { mutate: runTest, isPending: testing } = useMutation({
    fn: () => api.postJson(paths.settings.webhooksTest, {
        type: formType, url: formUrl, secret: formSecret, to: formTo,
        smtp_host: formSMTPHost, smtp_port: parseInt(formSMTPPort) || 587,
        smtp_user: formSMTPUser, smtp_pass: formSMTPPass, from: formFrom,
      }),
    onSuccess: () => {
      setTestResult("");
      toast.success(t("integrations.toast.test_sent"));
    },
    onError: () => setTestResult(t("integrations.network_error")),
  });

  function testNotification() {
    if (testing) return;
    setTestResult(t("integrations.sending"));
    void runTest();
  }

  function getIcon(type: string): React.ReactNode {
    switch (type) {
      case "webhook": return <Link2 className="size-4" />;
      case "notification": return <Bell className="size-4" />;
      case "slack": return <MessageCircle className="size-4" />;
      case "discord": return <MessageCircle className="size-4" />;
      case "email": return <Mail className="size-4" />;
      case "telegram": return <Send className="size-4" />;
      case "jira": return <Shield className="size-4" />;
      case "thehive": return <Shield className="size-4" />;
      default: return <Plug className="size-4" />;
    }
  }

  const actions = (
    <Button variant="ghost" onClick={fetchIntegrations}><RefreshCw className="size-4" /> {t("integrations.refresh")}</Button>
  );

  const body = (
    <>
      {embedded && <div className="flex items-center justify-end">{actions}</div>}
      {loading ? (
        <div className="flex items-center justify-center py-16">
          <Spinner />
        </div>
      ) : (
        <>
          {error && (
            <ErrorState message={error} className="mb-4" />
          )}
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 gap-4 sm:gap-5 mb-6">
            {integrations.length === 0 ? (
              <Card className="col-span-full p-(--card-spacing) text-center">
                <EmptyState icon={Plug} title={t("integrations.empty_title")} message={t("integrations.empty_desc")} />
              </Card>
            ) : (
              integrations.map((intg, i) => (
                <Card key={intg.id ?? `ro-${i}`} className="p-(--card-spacing) flex items-center gap-3">
                  <div className="size-10 flex items-center justify-center rounded-xl bg-secondary ring-1 ring-border/50 text-primary">{getIcon(intg.type)}</div>
                  <div className="flex-1 flex flex-col min-w-0">
                    <span className="text-sm font-semibold text-foreground">{intg.name}</span>
                    <span className="text-xs-sm uppercase text-muted-foreground">{intg.type}</span>
                    {intg.endpoint && <span className="text-xs text-muted-foreground truncate">{intg.endpoint}</span>}
                  </div>
                  <div className="flex flex-col items-end gap-1">
                    <Badge variant={intg.enabled ? "success" : "secondary"}>
                      {intg.enabled ? t("integrations.active") : t("integrations.disabled")}
                    </Badge>
                    {!intg.readonly && intg.id ? (
                      <div className="flex gap-1">
                        <Button variant="ghost" size="icon-sm" onClick={() => toggleIntegration(intg.id)} aria-label={t("integrations.a11y_toggle")}>
                          <Power className="size-3.5" />
                        </Button>
                        <Button variant="ghost" size="icon-sm" onClick={() => deleteIntegration(intg.id)} aria-label={t("common.delete")}>
                          <Trash2 className="size-3.5 text-destructive-ink" />
                        </Button>
                      </div>
                    ) : null}
                  </div>
                </Card>
              ))
            )}
          </div>

          <SectionCard
            title={t("integrations.save_title")}
            icon={Plug}
            tone="primary"
            headerAccent
            className="mb-6"
          >
            <div className="p-(--card-spacing)">
            <p className="text-xs text-muted-foreground mb-3">{t("integrations.save_desc")}</p>
            <div className="space-y-2">
              <div className="flex flex-col sm:flex-row gap-2">
                <Select value={formType} onValueChange={(v) => setFormType(v ?? "slack")}>
                  <SelectTrigger className="w-full sm:w-48">
                    <SelectValue placeholder="Slack" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="slack">Slack</SelectItem>
                    <SelectItem value="discord">Discord</SelectItem>
                    <SelectItem value="email">{t("integrations.type_email")}</SelectItem>
                    <SelectItem value="telegram">Telegram</SelectItem>
                    <SelectItem value="generic">{t("integrations.type_generic")}</SelectItem>
                    <SelectItem value="webhook">{t("integrations.type_webhook")}</SelectItem>
                    <SelectItem value="jira">JIRA</SelectItem>
                    <SelectItem value="thehive">TheHive</SelectItem>
                  </SelectContent>
                </Select>
                <div className="min-w-0 flex-1 space-y-1">
                  <Input id="int-name" aria-label={t("integrations.a11y_name")} name="int-name" value={formName} onChange={e => { setFormName(e.target.value); if (formErrors.name) setFormErrors({ ...formErrors, name: undefined }); }} placeholder={t("integrations.name_placeholder")} aria-invalid={!!formErrors.name} aria-describedby={formErrors.name ? "int-name-error" : undefined} />
                  <FieldError id="int-name-error">{formErrors.name}</FieldError>
                </div>
                <div className="min-w-0 flex-1 space-y-1">
                  <Input id="int-url" aria-label={t("integrations.webhook_url")} name="int-url" value={formUrl} onChange={e => { setFormUrl(e.target.value); if (formErrors.url) setFormErrors({ ...formErrors, url: undefined }); }} placeholder={t("integrations.webhook_url")} aria-invalid={!!formErrors.url} aria-describedby={formErrors.url ? "int-url-error" : undefined} />
                  <FieldError id="int-url-error">{formErrors.url}</FieldError>
                </div>
              </div>
              <div className="flex flex-col sm:flex-row gap-2">
                <Input aria-label={t("integrations.email_to")} name="int-to" value={formTo} onChange={e => setFormTo(e.target.value)} placeholder={t("integrations.email_to")} />
                <Input aria-label={t("integrations.a11y_secret")} name="int-secret" type="password" autoComplete="off" value={formSecret} onChange={e => setFormSecret(e.target.value)} placeholder={t("integrations.secret_token")} />
              </div>
              {formType === "email" && (
                <div className="flex flex-wrap gap-2">
                  <Input id="int-smtp-host" aria-label={t("integrations.smtp_host")} name="smtp-host" value={formSMTPHost} onChange={e => { setFormSMTPHost(e.target.value); if (formErrors.smtp) setFormErrors({ ...formErrors, smtp: undefined }); }} placeholder={t("integrations.smtp_host")} aria-invalid={!!formErrors.smtp} aria-describedby={formErrors.smtp ? "int-smtp-error" : undefined} />
                  <Input id="int-smtp-port" aria-label={t("integrations.smtp_port")} name="smtp-port" value={formSMTPPort} onChange={e => { setFormSMTPPort(e.target.value); if (formErrors.smtp) setFormErrors({ ...formErrors, smtp: undefined }); }} placeholder={t("integrations.smtp_port")} aria-invalid={!!formErrors.smtp} aria-describedby={formErrors.smtp ? "int-smtp-error" : undefined} />
                  <Input aria-label={t("integrations.smtp_user")} name="smtp-user" value={formSMTPUser} onChange={e => setFormSMTPUser(e.target.value)} placeholder={t("integrations.smtp_user")} />
                  <Input aria-label={t("integrations.smtp_pass")} name="smtp-pass" type="password" value={formSMTPPass} onChange={e => setFormSMTPPass(e.target.value)} placeholder={t("integrations.smtp_pass")} />
                  <Input aria-label={t("integrations.from_address")} name="smtp-from" value={formFrom} onChange={e => setFormFrom(e.target.value)} placeholder={t("integrations.from_address")} />
                </div>
              )}
              {formErrors.smtp && <FieldError id="int-smtp-error">{formErrors.smtp}</FieldError>}
              <Button onClick={saveIntegration} disabled={saving}>
                {saving ? <Spinner size="xs" /> : null}
                {t("integrations.save_btn")}
              </Button>
            </div>
            </div>
          </SectionCard>

          <SectionCard
            title={t("integrations.test_title")}
            icon={Send}
            tone="info"
            headerAccent
          >
            <div className="p-(--card-spacing)">
            <p className="text-xs text-muted-foreground">{t("integrations.test_desc")}</p>
            <div className="mt-3 flex items-center gap-3">
              <Button variant="outline" onClick={testNotification} disabled={testing} aria-busy={testing}>{t("integrations.send_test")}</Button>
              {testResult && (
                <span className="text-xs text-muted-foreground">{testResult}</span>
              )}
            </div>
            </div>
          </SectionCard>
        </>
      )}
      {modal}
    </>
  );

  return embedded ? (
    <div className="space-y-6">{body}</div>
  ) : (
    <PageContainer title={t("integrations.title")} subtitle={t("integrations.subtitle")} actions={actions}>
      {body}
    </PageContainer>
  );
}
