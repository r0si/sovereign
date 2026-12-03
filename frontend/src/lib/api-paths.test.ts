import { describe, it, expect } from "vitest";
import { paths, DUAL_USE_PREFIXES } from "./api-paths";

describe("api paths", () => {
  it("agents list is under /api", () => {
    expect(paths.agents.list()).toBe("/api/agents");
    expect(paths.agents.list("page=1")).toBe("/api/agents?page=1");
  });
  it("listeners and credentials use /api prefix", () => {
    expect(paths.listeners.list).toMatch(/^\/api\//);
    expect(paths.credentials.byAgent("abc", 1)).toBe("/credentials?agent_id=abc&limit=1");
  });
  it("agent detail and tasks are dual-use /agents/:id layout", () => {
    expect(paths.agents.one("x")).toBe("/agents/x");
    expect(paths.agents.task("x", 9)).toBe("/agents/x/tasks/9");
    expect(paths.agents.screenshot("x")).toBe("/agents/x/screenshot?format=json");
    expect(paths.agents.remoteInput("x")).toBe("/api/agents/x/input");
    expect(paths.agents.batch).toBe("/agents/batch");
    expect(paths.agents.bulkResults()).toMatch(/^\/agents\/bulk\/results/);
    expect(paths.agents.command("x")).toBe("/agents/x/command");
    expect(paths.agents.transport("x")).toBe("/agents/x/transport");
    expect(paths.agents.filesSearch("x")).toBe("/agents/x/files/search");
    expect(paths.agents.filesScan("x")).toBe("/agents/x/files/scan");
    expect(paths.agents.filesThumb("x")).toBe("/agents/x/files/thumb");
    expect(paths.agents.filesThumbGet("x", "abc")).toBe("/agents/x/files/thumb/abc");
    expect(paths.agents.cmd("x", "shell")).toBe("/agents/x/shell");
    expect(paths.agents.cmd("x", "/files/ls")).toBe("/agents/x/files/ls");
    expect(paths.agents.tokenList("x")).toBe("/agents/x/token/list?format=json");
    expect(paths.agents.socksRelayStart("x")).toBe("/agents/x/socks_relay/start");
    expect(paths.agents.socksRelayStatus("x")).toBe("/agents/x/socks_relay/status");
    expect(paths.agents.cookieProxyStart("x")).toBe("/agents/x/cookie_proxy/start");
      expect(paths.agents.tunStart("x")).toBe("/agents/x/tun/start");
      expect(paths.identity.consent).toBe("/api/identity/consent");
  });
  it("loot is dual-use under /loot not /api/loot", () => {
    expect(paths.loot.page).toBe("/loot");
    expect(paths.loot.bulkDelete).toBe("/loot/bulk-delete");
    expect(DUAL_USE_PREFIXES).toContain("/loot");
  });
  it("dual-use list pages are not under /api", () => {
    expect(paths.notifications.list()).toMatch(/^\/notifications\?/);
    expect(paths.groups.list).toBe("/groups");
    expect(paths.users.list).toBe("/users");
    expect(paths.users.sessions("1")).toBe("/users/1/sessions");
    expect(paths.users.revokeSession("1", 7)).toBe("/users/1/sessions/7/revoke");
    expect(paths.users.revokeAllSessions("1")).toBe("/users/1/sessions/revoke-all");
    expect(paths.builds.list()).toBe("/builds");
    expect(paths.builds.list("page=1")).toBe("/builds?page=1");
    expect(paths.settings.root).toBe("/settings");
    expect(paths.settings.dbBackups).toBe("/settings/db/backups");
    expect(paths.audit.exportChain("format=ndjson")).toBe("/audit/export?format=ndjson");
    expect(paths.settings.dbRestore).toBe("/settings/db/restore");
    expect(paths.settings.dbBackupsDownload("x.db")).toContain("name=x.db");
    expect(paths.settings.configDownload).toBe("/settings/config/download");
    expect(paths.settings.maintenancePurge).toBe("/settings/maintenance/purge");
    expect(paths.settings.purge("tasks")).toBe("/settings/purge/tasks");
    expect(paths.audit.logs("page=1")).toBe("/audit/logs?page=1");
  });
  it("dashboard stats live under /api/v1", () => {
    expect(paths.dashboard.v1).toBe("/api/v1/dashboard");
  });
  it("report paths mix dual-use overview and /api/report sections", () => {
    expect(paths.report.overview).toBe("/report");
    expect(paths.report.history).toBe("/api/report/history");
    expect(paths.report.agents("start=1")).toBe("/api/report/agents?start=1");
  });
  it("report download targets the served endpoint, not the never-routed path", () => {
    // Served by handleAPIExportGeneratedReport. The old value,
    // /report/:id/download?format=, matched no route and 404'd the button.
    expect(paths.report.download(42)).toBe("/api/report/generated/42/download");
  });
  it("profile-rotate keeps the /api prefix its only registration uses", () => {
    // Registered as POST /api/agents/:id/profile-rotate (routes_misc.go) and
    // documented that way in api/openapi.yaml — unlike the bare
    // /agents/:id/config and /agents/:id/traffic-profile siblings.
    expect(paths.agents.profileRotate("a1")).toBe("/api/agents/a1/profile-rotate");
  });
  it("credentials list is dual-use /credentials while mutations stay /credentials", () => {
    expect(paths.credentials.list()).toBe("/credentials?format=json");
    expect(paths.credentials.list("")).toBe("/credentials");
    expect(paths.credentials.add).toBe("/credentials/add");
    expect(paths.credentials.one(9)).toBe("/credentials/9");
    expect(paths.credentials.batchTags).toBe("/credentials/batch/tags");
    expect(paths.credentials.options).toBe("/api/credentials/options");
  });
  it("listeners enable/disable under /api/listeners", () => {
    expect(paths.listeners.enable("1")).toBe("/api/listeners/1/enable");
    expect(paths.listeners.disable("1")).toBe("/api/listeners/1/disable");
  });
  it("phishing and automation paths are centralized", () => {
    expect(paths.phishing.campaigns).toBe("/phishing/campaigns");
    expect(paths.automation.rules).toBe("/api/automation/rules");
  });
  it("ai/plugins/bof helpers", () => {
    expect(paths.ai.sessionMessages("s1")).toBe("/ai/sessions/s1/messages");
    expect(paths.plugins.install("p")).toBe("/api/plugins/p/install");
    expect(paths.bof.upload).toContain("/api/bof/upload");
    expect(paths.bloodhound.list).toBe("/bloodhound/list");
    expect(paths.chat.history("ops")).toBe("/chat/history?channel=ops");
    expect(paths.mitre.phases).toBe("/mitre/phases");
    expect(paths.mitre.navigator).toBe("/api/mitre/navigator");
  });
  it("circuit breaker detail/events live on the dual-use prefix", () => {
    expect(paths.circuitBreaker.detail).toBe("/circuit-breaker/detail");
    expect(paths.circuitBreaker.events).toBe("/circuit-breaker/events");
    expect(paths.circuitBreaker.config).toBe("/circuit-breaker/config");
    expect(paths.circuitBreaker.reset(7)).toBe("/circuit-breaker/reset/7");
  });
});
