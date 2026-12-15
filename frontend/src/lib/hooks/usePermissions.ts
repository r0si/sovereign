import type { PermissionKey } from "@/lib/permissions";

const allow = (...args: unknown[]) => {
  void args;
  return true;
};

/**
 * Single-admin mode: the authenticated operator is always the sole admin
 * with full capabilities across the console.
 */
export function usePermissions() {
  return {
    permissions: null as readonly PermissionKey[] | null,
    role: "admin",
    isGlobalAdmin: true,
    can: allow as (perm: PermissionKey) => boolean,
    canAny: allow as (perms: readonly PermissionKey[]) => boolean,
    canAll: allow as (perms: readonly PermissionKey[]) => boolean,
  };
}
