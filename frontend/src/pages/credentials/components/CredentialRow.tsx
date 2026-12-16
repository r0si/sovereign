
import { memo } from "react";
import { TableCell, TableRow } from "@/components/ui/table";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Permission } from "@/components/ui/permission";
import { Checkbox } from "@/components/ui/checkbox";
import { CopyButton } from "@/components/ui/copy-button";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import {
  CircleCheck,
  CircleQuestionMark,
  Database,
  Eye,
  EyeOff,
  PenLine,
  History,
  Pencil,
  Shield,
  ShieldCheck,
  Trash2,
  WandSparkles,
} from "lucide-react";
import { TYPE_BADGE_VARIANT, type VaultEntry } from "./types";

interface CredentialRowProps {
  entry: VaultEntry;
  isSelected: boolean;
  showPassword: boolean;
  showHash: boolean;
  onToggleSelect: (id: string) => void;
  onToggleConfirm: (entry: VaultEntry) => void;
  onEdit: (entry: VaultEntry) => void;
  onDelete: (id: string) => void;
  onVerify?: (entry: VaultEntry) => void;
  onMarkUsed?: (id: string) => void;
  togglePasswordVisibility: (id: string) => void;
  toggleHashVisibility: (id: string) => void;
  t: (key: string) => string;
}

// A value that survived decryption as FC2ENC: ciphertext (wrong/rotated key
// without fallback): show a red marker instead of the useless blob, and never
// offer to copy it as if it were the secret.
function isUndecryptable(value: string | undefined): boolean {
  return !!value && value.startsWith("FC2ENC:");
}

function CredentialRowInner({  entry,
  isSelected,
  showPassword,
  showHash,
  onToggleSelect,
  onToggleConfirm,
  onEdit,
  onDelete,
  onVerify,
  onMarkUsed,
  togglePasswordVisibility,
  toggleHashVisibility,
  t,
}: CredentialRowProps) {
  const expiryState = entry.expiry_state || "unknown";
  return (
    <TableRow className="hover:bg-muted/50 transition-colors">
      <TableCell className="py-3 px-2">
        <Checkbox checked={isSelected} onCheckedChange={() => onToggleSelect(entry.id)} aria-label={t("cred.select_entry")} />
      </TableCell>
      <TableCell className="py-3 px-4">
        <div className="flex items-center gap-2">
          <Badge variant={TYPE_BADGE_VARIANT[entry.type] || "outline"}>
            {entry.type || "unknown"}
          </Badge>
          {entry.subtype && <span className="text-xs text-muted-foreground">{entry.subtype}</span>}
        </div>
      </TableCell>
      <TableCell className="py-3 px-4 font-medium text-foreground">{entry.username}</TableCell>
      <TableCell className="py-3 px-4 font-mono text-xs">
        {entry.password ? (
          isUndecryptable(entry.password) ? (
            <Badge variant="destructive">{t("cred.undecryptable")}</Badge>
          ) : (
          <div className="flex items-center gap-1">
            <span className="text-muted-foreground">
              {showPassword ? entry.password : "????????"}
            </span>
            <Button
              variant="ghost"
              size="icon-sm"
              onClick={() => togglePasswordVisibility(entry.id)}
              aria-label={showPassword ? t("cred.hide_password") : t("cred.show_password")}
            >
              {showPassword ? <EyeOff className="size-3" /> : <Eye className="size-3" />}
            </Button>
            <CopyButton
              text={entry.password}
              label={t("cred.copy_password")}
              title={t("cred.copy_password")}
              size="icon-xs"
            />
          </div>
          )
        ) : (
          <span className="text-muted-foreground">-</span>
        )}
      </TableCell>
      <TableCell className="max-sm:hidden py-3 px-4 font-mono text-xs">
        {entry.hash ? (
          isUndecryptable(entry.hash) ? (
            <Badge variant="destructive">{t("cred.undecryptable")}</Badge>
          ) : (
          <div className="flex items-center gap-1">
            <span
              className={`text-muted-foreground ${showHash ? "max-w-[220px] truncate" : ""}`}
              title={showHash ? entry.hash : undefined}
            >
              {showHash ? entry.hash : "????????"}
            </span>
            <Button
              variant="ghost"
              size="icon-sm"
              onClick={() => toggleHashVisibility(entry.id)}
              aria-label={showHash ? t("cred.hide_hash") : t("cred.show_hash")}
            >
              {showHash ? <EyeOff className="size-3" /> : <Eye className="size-3" />}
            </Button>
            <CopyButton
              text={entry.hash}
              label={t("cred.copy_hash")}
              title={t("cred.copy_hash")}
              size="icon-xs"
            />
          </div>
          )
        ) : (
          <span className="text-muted-foreground">-</span>
        )}
      </TableCell>
      <TableCell className="max-sm:hidden py-3 px-4 text-muted-foreground">{entry.domain || "-"}</TableCell>
      <TableCell className="max-sm:hidden py-3 px-4 text-xs text-muted-foreground">
        {entry.source === "mimikatz" ? <WandSparkles className="size-3 text-warning-ink mr-1" /> : entry.source === "sam" ? <Database className="size-3 text-info-ink mr-1" /> : entry.source === "kerberoast" ? <Shield className="size-3 text-warning-ink mr-1" /> : <PenLine className="size-3 text-muted-foreground mr-1" />}
        {entry.source || "manual"}
      </TableCell>
      <TableCell className="max-sm:hidden py-3 px-4">
        <Button
          variant="ghost"
          size="sm"
          onClick={() => onToggleConfirm(entry)}
          className={entry.confirmed ? "text-primary hover:bg-success/10 dark:text-chart-1 dark:hover:bg-success/20" : "text-muted-foreground hover:bg-muted"}
        >
          {entry.confirmed ? <CircleCheck className="size-4" /> : <CircleQuestionMark className="size-4" />}
          {entry.confirmed ? t("cred.confirmed") : t("cred.unconfirmed")}
        </Button>
        {entry.lifecycle && (
          <Badge variant={
            entry.lifecycle === "verified" ? "success" :
            entry.lifecycle === "used" ? "warning" :
            entry.lifecycle === "stale" ? "destructive" : "outline"
          } className="ml-1">
            {t(`cred.lifecycle_${entry.lifecycle}`)}
          </Badge>
        )}
      </TableCell>
      <TableCell className="max-sm:hidden py-3 px-4">
        <Badge variant={
          entry.expiry_state === "expired" ? "destructive" :
          expiryState === "expiring" ? "warning" :
          expiryState === "valid" ? "success" : "outline"
        }>
          {t(`cred.expiry_${expiryState}`)}
        </Badge>
        {expiryState !== "unknown" && entry.expires_at && (
          <div className="mt-1 text-xs text-muted-foreground">{entry.expires_at.slice(0, 10)}</div>
        )}
        {expiryState !== "unknown" && entry.renew_until && (
          <div className="text-xs text-muted-foreground">
            {t("cred.renew_until_label")}{entry.renew_until.slice(0, 10)}
          </div>
        )}
      </TableCell>
      <TableCell className="max-sm:hidden py-3 px-4">
        {entry.tags ? (
          <div className="flex flex-wrap gap-1">
            {entry.tags.split(",").map(tag => (
              <Badge key={tag} variant="outline">{tag.trim()}</Badge>
            ))}
          </div>
        ) : (
          <span className="text-muted-foreground text-xs">-</span>
        )}
      </TableCell>
      <TableCell className="py-3 px-4 text-center whitespace-nowrap">
        {entry.password && onVerify && (
          <Tooltip>
            <TooltipTrigger render={<Button variant="ghost" size="icon-sm" onClick={() => onVerify(entry)} aria-label={t("cred.verify")} />}>
              <ShieldCheck className="size-4" />
            </TooltipTrigger>
            <TooltipContent>{t("cred.verify")}</TooltipContent>
          </Tooltip>
        )}
        {onMarkUsed && (
          <Tooltip>
            <TooltipTrigger render={<Button variant="ghost" size="icon-sm" onClick={() => onMarkUsed(entry.id)} aria-label={t("cred.mark_used")} />}>
              <ShieldCheck className="size-4 text-warning-ink" />
            </TooltipTrigger>
            <TooltipContent>{t("cred.mark_used")}</TooltipContent>
          </Tooltip>
        )}
        <Tooltip>
          <TooltipTrigger render={<Button variant="ghost" size="icon-sm" onClick={() => onEdit(entry)} aria-label={t("cred.edit_title")} />}>
            <Pencil className="size-4" />
          </TooltipTrigger>
          <TooltipContent>{t("common.edit")}</TooltipContent>
        </Tooltip>
        <Permission perms="credentials.delete">
        <Tooltip>
          <TooltipTrigger render={<Button variant="ghost" size="icon-sm" onClick={() => onDelete(entry.id)} className="text-destructive-ink hover:text-destructive-ink/80 hover:bg-destructive/5" aria-label={t("cred.delete_title")} />}>
            <Trash2 className="size-4" />
          </TooltipTrigger>
          <TooltipContent>{t("common.delete")}</TooltipContent>
        </Tooltip>
        </Permission>
        <Tooltip>
          <TooltipTrigger render={<a href={`/events?tab=tasks&credential_id=${encodeURIComponent(entry.id)}`} data-testid={`credential-tasks-link-${entry.id}`} aria-label={t("cred.view_related_tasks")} className="inline-flex items-center justify-center size-7 rounded-md hover:bg-muted" />}>
            <History className="size-4" />
          </TooltipTrigger>
          <TooltipContent>{t("cred.view_related_tasks")}</TooltipContent>
        </Tooltip>
      </TableCell>
    </TableRow>
  );
}

export const CredentialRow = memo(CredentialRowInner);
