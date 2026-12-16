import { useI18n } from "@/lib/i18n";
import { SettingsData } from "./types";
import { Card } from "@/components/ui/card";
import { CardHeaderRow } from "@/components/ui/card-header-row";
import { Button } from "@/components/ui/button";
import { Key, Lock, RotateCw } from "lucide-react";
import { usePermissions } from "@/lib/hooks/usePermissions";

// Single-exe console: there is no account and no password, so this section
// only manages the operator-plane API-key secret rotation.
export default function SecuritySection({
  data,
  saving,
  onRegenerateJWT,
}: {
  data: SettingsData;
  saving: boolean;
  onRegenerateJWT: () => void;
}) {
  const { t } = useI18n();
  const { can, isGlobalAdmin } = usePermissions();
  const canRotateJWT = isGlobalAdmin && can("settings.write");

  return (
    <Card className="overflow-hidden">
      <CardHeaderRow icon={Lock} tone="muted" title={t("settings.security.title")} description={t("settings.security.subtitle")} />
      <div className="p-(--card-spacing) space-y-6">
        {canRotateJWT && (
        <div>
          <h3 className="text-sm font-semibold text-foreground mb-4 flex items-center gap-2"><Key className="size-4" />{t("settings.security.jwt_secret")}</h3>
          <div className="flex items-center gap-4 p-4 bg-warning/10 rounded-lg border border-warning/20">
            <div className="flex-1">
              <div className="text-xs text-warning-ink font-medium mb-1">{t("settings.security.current_key")}</div>
              <code className="text-sm font-mono text-warning-ink break-all select-all">{data.jwt_masked ?? "????????"}</code>
            </div>
            <Button onClick={onRegenerateJWT} size="lg" disabled={saving} className="shrink-0 px-4 bg-warning/15 text-warning-ink hover:bg-warning/25 text-sm font-medium transition-colors disabled:opacity-50">
              <RotateCw className="size-4" />{t("settings.security.regenerate")}
            </Button>
          </div>
        </div>
        )}
      </div>
    </Card>
  );
}
