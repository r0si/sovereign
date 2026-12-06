/**
 * Every permission wire value, mirroring src/lib/permission-keys.ts.
 *
 * The static-UI specs grant all of them: they exercise layout and data
 * rendering, not authorization (the Go server and the nav-perms gate own
 * that). Missing a permission here does not fail the page it belongs to --
 * the router answers /forbidden, which used to look like a passing smoke test.
 */
export const ALL_PERMISSIONS = [
  "agents.delete",
  "agents.read",
  "agents.write",
  "ai.configure",
  "ai.knowledge.manage",
  "ai.use",
  "audit.read",
  "automation.read",
  "automation.write",
  "bulk_export",
  "campaigns.read",
  "campaigns.write",
  "credentials.delete",
  "credentials.read",
  "credentials.write",
  "files.read",
  "files.write",
  "groups.read",
  "groups.write",
  "intel.read",
  "intel.write",
  "listeners.delete",
  "listeners.read",
  "listeners.write",
  "notifications.read",
  "notifications.write",
  "opsec.read",
  "opsec.write",
  "plugins.delete",
  "plugins.execute",
  "plugins.read",
  "plugins.write",
  "settings.read",
  "settings.write",
  "tasks.delete",
  "tasks.read",
  "tasks.write",
  "users.delete",
  "users.read",
  "users.write",
] as const;
