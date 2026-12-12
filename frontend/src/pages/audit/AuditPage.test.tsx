import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { useEffect } from "react";
import { MemoryRouter, useLocation } from "react-router-dom";
import AuditPage from "@/pages/audit/AuditPage";
import { api } from "@/lib/api";
import { downloadBlob } from "@/lib/download";
import type * as DownloadModule from "@/lib/download";

vi.mock("@/lib/api", () => ({ api: { get: vi.fn(), downloadGet: vi.fn() } }));
vi.mock("@/lib/i18n", () => ({ useI18n: () => ({ t: (k: string) => k }) }));
vi.mock("sonner", () => ({ toast: { error: vi.fn(), success: vi.fn() } }));
vi.mock("@/lib/download", async (importOriginal) => {
  const actual = await importOriginal<typeof DownloadModule>();
  return { ...actual, downloadBlob: vi.fn() };
});

// The probe records the address bar. It writes into an object rather than a
// plain variable so the render stays pure (the lint rule forbids reassigning
// an outer binding during render).
const locationProbe = { search: "" };
function LocationProbe() {
  const location = useLocation();
  useEffect(() => {
    locationProbe.search = location.search;
  }, [location.search]);
  return null;
}

beforeEach(() => {
  locationProbe.search = "";
  vi.clearAllMocks();
  vi.mocked(api.get).mockImplementation(async (path: string) => {
    const p = String(path);
    if (p.startsWith("/audit/logins")) return { events: [], total: 0, summary: null };
    if (p.startsWith("/audit/actions")) return { actions: [], categories: [] };
    if (p.startsWith("/audit/verify")) return { ok: true, checked: 42, first_bad_id: 0, reason: "" };
    if (p.startsWith("/audit/logs")) return { logs: [], total: 0, failed: 0 };
    if (p.startsWith("/users")) return { users: [] };
    return {};
  });
});

function renderPage(entry = "/audit") {
  return render(
    <MemoryRouter initialEntries={[entry]}>
      <LocationProbe />
      <AuditPage />
    </MemoryRouter>,
  );
}

describe("AuditPage tabs", () => {

  it("opens the operations tab pinned to a beacon from a deep link", async () => {
    renderPage("/audit?tab=operations&agent_id=agent-abc");

    const tab = screen.getByRole("tab", { name: /audit\.tab_operations/ });
    expect(tab.getAttribute("aria-selected")).toBe("true");

    await waitFor(() => {
      const call = vi.mocked(api.get).mock.calls.find(([path]) => String(path).startsWith("/audit/logs"));
      expect(call).toBeTruthy();
      expect(String(call?.[0])).toContain("agent_id=agent-abc");
    });
  });

  it("opens the operations tab with the filters a deep link carries", async () => {
    renderPage("/audit?tab=operations&result=failed&range=24h");

    await waitFor(() => {
      const call = vi.mocked(api.get).mock.calls.find(([path]) => String(path).startsWith("/audit/logs"));
      expect(call).toBeTruthy();
      expect(String(call?.[0])).toContain("result=failed");
      expect(String(call?.[0])).toContain("since=24h");
    });
  });

  it("opens the login tab on the new-address sign-ins from a deep link", async () => {
    renderPage("/audit?tab=logins&new_ip=1&range=24h");

    await waitFor(() => {
      const call = vi.mocked(api.get).mock.calls.find(([path]) => String(path).startsWith("/audit/logins"));
      expect(call).toBeTruthy();
      expect(String(call?.[0])).toContain("new_ip=1");
      expect(String(call?.[0])).toContain("since=24h");
    });
  });

  it("keeps the selected tab in the address bar", async () => {
    renderPage();
    fireEvent.click(await screen.findByRole("tab", { name: /audit\.tab_operations/ }));

    // The tab is part of the URL now: a drill-down from the dashboard has to
    // land on the right tab, and a reload has to keep it.
    await waitFor(() => expect(locationProbe.search).toContain("tab=operations"));
  });

  it("renders a readable action label with the raw code", async () => {
    vi.mocked(api.get).mockImplementation(async (path: string) => {
      const p = String(path);
      if (p.startsWith("/users")) return { users: [] };
      if (p.startsWith("/audit/logs")) {
        return {
          logs: [{ id: 1, user: "alice", action: "user_create", success: true, created_at: "2026-11-10T10:00:00Z" }],
          total: 1,
          failed: 0,
        };
      }
      return {};
    });

    renderPage();
    expect(await screen.findByText("User create")).toBeTruthy();
    expect(screen.getByText("user_create")).toBeTruthy();
  });

  it("verifies the newest audit rows on demand", async () => {
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: /audit\.verify_chain/ }));

    expect(await screen.findByText("audit.verify_ok")).toBeTruthy();
    const call = vi.mocked(api.get).mock.calls.find(([p]) => String(p).startsWith("/audit/verify"));
    expect(String(call?.[0])).toContain("limit=5000");
  });

  it("does not call tenant row validation a complete global chain", async () => {
    vi.mocked(api.get).mockImplementation(async (path: string) => {
      const p = String(path);
      if (p.startsWith("/audit/verify")) {
        return { ok: true, checked: 12, scope: "tenant", anchor_applicable: false };
      }
      if (p.startsWith("/audit/logs")) return { logs: [], total: 0, failed: 0 };
      if (p.startsWith("/users")) return { users: [] };
      return {};
    });
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: /audit\.verify_chain/ }));
    expect(await screen.findByText("audit.verify_tenant_ok")).toBeTruthy();
    expect(screen.getByText("audit.verify_tenant_scope")).toBeTruthy();
    expect(screen.queryByText("audit.verify_ok")).toBeNull();
  });

  it("shows the first broken row when verification fails", async () => {
    vi.mocked(api.get).mockImplementation(async (path: string) => {
      const p = String(path);
      if (p.startsWith("/audit/verify")) {
        return { ok: false, checked: 100, first_bad_id: 7, reason: "hash mismatch" };
      }
      if (p.startsWith("/audit/logs")) return { logs: [], total: 0, failed: 0 };
      if (p.startsWith("/users")) return { users: [] };
      return {};
    });

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: /audit\.verify_chain/ }));
    expect(await screen.findByText("audit.verify_failed")).toBeTruthy();
  });
});

describe("AuditPage chain export", () => {
  it("exports the backend chain with the applied filters, not the visible page", async () => {
    vi.mocked(api.downloadGet).mockResolvedValue({ blob: new Blob(["row"]), filename: "audit-chain.ndjson" });
    renderPage("/audit?agent_id=agent-1&user=alice&action=create");
    fireEvent.click(await screen.findByRole("button", { name: /audit\.export_chain/ }));
    await waitFor(() => expect(api.downloadGet).toHaveBeenCalledTimes(1));
    const exported = String(vi.mocked(api.downloadGet).mock.calls[0][0]);
    expect(exported).toContain("/audit/export?");
    expect(exported).toContain("format=ndjson");
    expect(exported).toContain("agent_id=agent-1");
    expect(exported).toContain("user=alice");
    expect(exported).toContain("action=create");
    expect(exported).toContain("match=contains");
    expect(downloadBlob).toHaveBeenCalledTimes(1);
  });
});
