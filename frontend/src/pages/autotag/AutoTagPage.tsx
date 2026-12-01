import { PageContainer } from "@/components/ui/page-container";

import { useState } from "react";
import { api } from "@/lib/api";
import { paths } from "@/lib/api-paths";
import { useApiResource } from "@/lib/hooks/useApiResource";
import { EmptyState } from "@/components/ui/empty-state";
import { DataError } from "@/components/ui/data-state";
import { useConfirm } from "@/lib/hooks/useConfirm";
import { useTransientMessage } from "@/lib/hooks/useTransientMessage";
import { Banner } from "@/components/ui/banner";
import { Card } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Permission } from "@/components/ui/permission";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogFooter,
} from "@/components/ui/dialog";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Pencil, Play, Plus, Trash2, Wand2, X } from "lucide-react";
import { useI18n } from "@/lib/i18n";
import { Field } from "@/components/ui/field";

interface AgentTag {
  id: string;
  name: string;
  color: string;
}

interface AutoTagRule {
  id: string;
  name: string;
  enabled: boolean;
  condition: string;
  tag_id: string;
  priority: number;
  created_at: string;
  updated_at: string;
  tag?: AgentTag;
}

interface TagCondition {
  _key?: number;
  field: string;
  op: string;
  value: string;
}

let conditionKeyCounter = 0;

const FIELDS = ["hostname", "os", "arch", "ip", "username", "domain", "process_name", "external_ip"];
const OPS = ["contains", "equals", "starts_with", "regex", "not_equals"];

// Rendered 'field op "value" AND ...' for each unique condition string,
// parsed once per unique value instead of re-parsing every card on every
// render. Keyed by the raw string so an edited rule (new condition text)
// renders fresh even under the same rule id.
const conditionRenderCache = new Map<string, string>();

function renderCondition(raw: string): string {
  const cached = conditionRenderCache.get(raw);
  if (cached !== undefined) return cached;
  let rendered: string;
  try {
    const c = JSON.parse(raw) as TagCondition[];
    rendered = c.map((cc) => `${cc.field} ${cc.op} "${cc.value}"`).join(" AND ");
  } catch {
    rendered = raw;
  }
  conditionRenderCache.set(raw, rendered);
  return rendered;
}

export default function AutoTagPage({ embedded = false }: { embedded?: boolean } = {}) {
  const { t } = useI18n();
  const [showForm, setShowForm] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [name, setName] = useState("");
  const [tagId, setTagId] = useState("");
  const [priority, setPriority] = useState(0);
  const [conditions, setConditions] = useState<TagCondition[]>(() => {
    conditionKeyCounter++;
    return [{ _key: conditionKeyCounter, field: "hostname", op: "contains", value: "" }];
  });
  const { confirm, modal } = useConfirm();
  const { message, showMessage, clearMessage } = useTransientMessage();

  const { data, loading, error, refresh: fetchData } = useApiResource<{ rules: AutoTagRule[]; tags: AgentTag[] }>({
    fetcher: async () => {
      const [r, t] = await Promise.all([
        api.get<{ rules: AutoTagRule[] }>(paths.autotag.rules),
        api.get<{ tags: AgentTag[] } | AgentTag[]>(paths.tags.list),
      ]);
      return { rules: r.rules || [], tags: Array.isArray(t) ? t : t.tags || [] };
    },
    errorMessage: t("autotag.load_failed"),
  });
  const rules = data?.rules ?? [];
  const tags = data?.tags ?? [];

  function resetForm() {
    conditionKeyCounter++;
    setName(""); setTagId(""); setPriority(0); setConditions([{ _key: conditionKeyCounter, field: "hostname", op: "contains", value: "" }]); setEditingId(null);
  }

  async function handleSave() {
    if (!name || !tagId || conditions.length === 0 || conditions.some(c => !c.value)) {
      showMessage(t("autotag.fill_fields"), { tone: "warning" }); return;
    }
    const body = { name, enabled: true, condition: conditions, tag_id: tagId, priority };
    try {
      if (editingId) {
        await api.putJson(paths.autotag.rule(editingId), body);
      } else {
        await api.postJson(paths.autotag.rules, body);
      }
      resetForm(); setShowForm(false); showMessage(t("autotag.saved"), { tone: "success" }); fetchData();
    } catch { showMessage(t("autotag.save_failed"), { tone: "destructive" }); }
  }

  async function handleToggle(id: string) {
      try { await api.postJson(paths.autotag.toggle(id), {}); fetchData(); }
    catch { showMessage(t("autotag.toggle_failed"), { tone: "destructive" }); }
  }

  async function handleDelete(id: string) {
    if (!(await confirm({ message: t("autotag.delete_confirm") }))) return;
    try { await api.del(paths.autotag.rule(id)); fetchData(); }
    catch { showMessage(t("autotag.delete_failed"), { tone: "destructive" }); }
  }

  async function handleApplyAll() {
    try {
      const res = await api.postJson<{ data?: { applied: number } }>(paths.autotag.apply, {});
      showMessage(t("autotag.applied", { count: res.data?.applied ?? 0 }), { tone: "success" });
    } catch { showMessage(t("autotag.apply_failed"), { tone: "destructive" }); }
  }

  function editRule(rule: AutoTagRule) {
    setEditingId(rule.id);
    setName(rule.name);
    setTagId(rule.tag_id);
    setPriority(rule.priority);
    try { setConditions(JSON.parse(rule.condition)); }
    catch { setConditions([{ field: "hostname", op: "contains", value: "" }]); }
    setShowForm(true);
  }

  function addCondition() {
    conditionKeyCounter++;
    setConditions([...conditions, { _key: conditionKeyCounter, field: "hostname", op: "contains", value: "" }]);
  }

  function removeCondition(i: number) {
    if (conditions.length <= 1) return;
    setConditions(conditions.filter((_, idx) => idx !== i));
  }

  function updateCondition(i: number, key: keyof TagCondition, val: string) {
    const c = [...conditions];
    c[i] = { ...c[i], [key]: val };
    setConditions(c);
  }

  return (
    <PageContainer embedded={embedded} title={t("autotag.title")} subtitle={t("autotag.subtitle")} actions={<>
        <Permission perms="settings.write">
        <Button onClick={handleApplyAll}>
          <Play className="size-4" /> {t("autotag.apply_all")}
        </Button>
        <Button onClick={() => { resetForm(); setShowForm(true); }}>
          <Plus className="size-4" /> {t("autotag.new_rule")}
        </Button>
        </Permission>
      </>}>
      {message && (
        <Banner tone={message.tone} className="mb-4 animate-fade-in" action={
          <Button variant="ghost" size="icon-sm" onClick={clearMessage} aria-label={t("common.dismiss")}>
            <X className="size-4" />
          </Button>
        }>
          {message.text}
        </Banner>
      )}

      

      <Permission perms="settings.write">
      <Dialog open={showForm} onOpenChange={(open) => { if (!open) { setShowForm(false); resetForm(); } }}>
        <DialogContent size="xl">
          <DialogHeader>
            <DialogTitle>{editingId ? t("autotag.edit_rule") : t("autotag.new_rule")}</DialogTitle>
          </DialogHeader>

          <div className="grid grid-cols-1 sm:grid-cols-3 gap-4">
            <Field label={t("autotag.name")} htmlFor="autotag-name">
              <Input id="autotag-name" value={name} onChange={(e) => setName(e.target.value)} />
            </Field>
            <Field label={t("autotag.tag")} htmlFor="autotag-tag">
              <Select value={tagId} onValueChange={(v) => setTagId(v ?? "")}>
                <SelectTrigger id="autotag-tag" className="w-full">
                  <SelectValue placeholder={t("autotag.select_tag")} />
                </SelectTrigger>
                <SelectContent>
                  {tags.map((t) => (
                    <SelectItem key={t.id} value={t.id}>{t.name}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <Field label={t("autotag.priority")} htmlFor="autotag-priority">
              <Input id="autotag-priority" type="number" value={priority} onChange={(e) => setPriority(parseInt(e.target.value) || 0)} />
            </Field>
          </div>

          <div>
            <Label className="mb-2">{t("autotag.conditions")}</Label>
            {conditions.map((c, i) => (
              <div key={c._key ?? i} className="flex flex-col sm:flex-row gap-2 mb-2">
                <Select value={c.field} onValueChange={(v) => updateCondition(i, "field", v ?? "")}>
                  <SelectTrigger className="w-full sm:w-40">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {FIELDS.map((f) => <SelectItem key={f} value={f}>{f}</SelectItem>)}

                  </SelectContent>
                </Select>
                <Select value={c.op} onValueChange={(v) => updateCondition(i, "op", v ?? "")}>
                  <SelectTrigger className="w-full sm:w-36">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {OPS.map((o) => <SelectItem key={o} value={o}>{o}</SelectItem>)}

                  </SelectContent>
                </Select>
                <Input
                  value={c.value}
                  onChange={(e) => updateCondition(i, "value", e.target.value)}
                  placeholder={t("autotag.value_ph")}
                  className="flex-1"
                />
                <Button variant="ghost" size="icon-sm" onClick={() => removeCondition(i)} className="text-destructive-ink hover:text-destructive-ink hover:bg-destructive/10" aria-label={t("common.remove")}>
                  <X className="size-4" />
                </Button>
              </div>
            ))}
            <Button variant="ghost" size="sm" onClick={addCondition} className="text-primary mt-1">
              <Plus className="size-4" /> {t("autotag.add_condition")}
            </Button>
          </div>

          <DialogFooter>
            <Button onClick={handleSave}>
              {editingId ? t("autotag.update") : t("autotag.create")}
            </Button>
            <Button variant="outline" onClick={() => { setShowForm(false); resetForm(); }}>
              {t("common.cancel")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      </Permission>

      {loading ? (
        <div className="space-y-2">
          {[1, 2, 3].map((i) => (
            <Card key={i} className="p-(--card-spacing)">
              <div className="flex items-center gap-4">
                <Skeleton className="w-8 h-5 rounded-full" />
                <div className="flex-1">
                  <Skeleton className="h-4 w-32 mb-2" />
                  <Skeleton className="h-3 w-64" />
                </div>
              </div>
            </Card>
          ))}
        </div>
      ) : rules.length === 0 ? (
          error ? (
            <DataError
              message={t("autotag.rules_unreadable", { message: error })}
              onRetry={() => void fetchData()}
            />
          ) : (
            <EmptyState icon={Wand2} title={t("autotag.empty_title")} message={t("autotag.empty_message")} />
          )
      ) : (
        <div className="space-y-2">
          {rules.map((rule) => (
            <Card key={rule.id} className="p-(--card-spacing) hover:shadow-md transition-shadow">
              <div className="flex items-center gap-4">
                <Permission perms="settings.write"><Switch checked={rule.enabled} onCheckedChange={() => handleToggle(rule.id)} aria-label={t("autotag.toggle_rule")} /></Permission>
                <div className="flex-1 min-w-0">
                  <div className="flex items-center gap-2 flex-wrap">
                    <span className="font-medium text-sm text-foreground">{rule.name}</span>
                    {rule.tag && (
                      <Badge variant="outline" style={{ backgroundColor: rule.tag.color + '20', color: rule.tag.color, borderColor: rule.tag.color + '40' }}>
                        {rule.tag.name}
                      </Badge>
                    )}
                    <span className="text-xs-sm text-muted-foreground">{t("autotag.priority_label")} {rule.priority}</span>
                  </div>
                  <div className="text-compact text-muted-foreground mt-0.5 font-mono truncate">
                    {renderCondition(rule.condition)}
                  </div>
                </div>
                <Permission perms="settings.write">
                <div className="flex gap-1 shrink-0">
                  <Button variant="outline" size="icon" onClick={() => editRule(rule)} aria-label={t("common.edit")}>
                    <Pencil className="size-4" />
                  </Button>
                  <Button variant="destructive" size="icon" onClick={() => handleDelete(rule.id)} aria-label={t("common.delete")}>
                    <Trash2 className="size-4" />
                  </Button>
                </div>
                </Permission>
              </div>
            </Card>
          ))}
        </div>
      )}
      {modal}
    </PageContainer>
  );
}
