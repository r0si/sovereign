import { useAppStore } from "@/lib/store";
import { can, canAny, canAll } from "@/lib/permissions";
import type { PermissionKey } from "@/lib/permissions";

/**
 * Current operator's effective permissions (from /api/me → data.permissions,
 * cached in the app store by the Sidebar fetch). The store keeps the user
 * level of detail; this hook exposes the permission predicates.
 */
export function usePermissions() {
  const permissions = useAppStore((s) => s.currentPermissions);
  const role = useAppStore((s) => s.currentUserRole);
  const tenantID = useAppStore((s) => s.currentTenantID);
  return {
    permissions,
    role,
    isGlobalAdmin: role === "admin" && tenantID === 0,
    can: (perm: PermissionKey) => can(permissions, perm),
    canAny: (perms: readonly PermissionKey[]) => canAny(permissions, perms),
    canAll: (perms: readonly PermissionKey[]) => canAll(permissions, perms),
  };
}