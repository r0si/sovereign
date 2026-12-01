import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { MemoryRouter, useLocation } from "react-router-dom";
import type { PermissionKey } from "@/lib/permission-keys";
import AssetOrganizationPage from "./AssetManagementPage";

const state = vi.hoisted(() => ({ currentPermissions: null as PermissionKey[] | null }));
vi.mock("@/lib/store", () => ({ useAppStore: (select: (value: typeof state) => unknown) => select(state) }));
vi.mock("@/lib/i18n", () => ({ registerFragment: vi.fn(), useI18n: () => ({ t: (key: string) => key }) }));
vi.mock("@/pages/tags/TagsPage", () => ({ default: () => <p>Tags content</p> }));
vi.mock("@/pages/groups/GroupsPage", () => ({ default: () => <p>Groups content</p> }));
vi.mock("@/pages/autotag/AutoTagPage", () => ({ default: () => <p>Rules content</p> }));

function Location() { return <output data-testid="location">{useLocation().search}</output>; }
function mount(url = "/asset-management") {
  return render(<MemoryRouter initialEntries={[url]}><AssetOrganizationPage /><Location /></MemoryRouter>);
}
beforeEach(() => { state.currentPermissions = ["agents.read", "groups.read", "settings.read"]; });
afterEach(cleanup);

it("loads only the active tab and retains query parameters on a switch", async () => {
  mount("/asset-management?tab=groups&filter=mine");
  await screen.findByText("Groups content");
  expect(screen.queryByText("Tags content")).toBeNull();
  fireEvent.click(screen.getByRole("tab", { name: "nav.tags" }));
  await screen.findByText("Tags content");
  expect(screen.getByTestId("location").textContent).toContain("filter=mine");
  expect(screen.getByTestId("location").textContent).toContain("tab=tags");
});

it("allows read-only tags users without exposing unauthorized tabs", async () => {
  state.currentPermissions = ["agents.read"];
  mount("/asset-management?tab=autotag");
  await screen.findByText("Tags content");
  expect(screen.queryByRole("tab", { name: "nav.autotag" })).toBeNull();
  expect(screen.queryByRole("tab", { name: "nav.groups" })).toBeNull();
});

it("does not mount a data page until permissions resolve", () => {
  state.currentPermissions = null;
  mount();
  expect(screen.queryByRole("tab")).toBeNull();
  expect(screen.queryByText("Tags content")).toBeNull();
});

it("explains an empty permission set without mounting any tool", () => {
  state.currentPermissions = [];
  mount();
  expect(screen.getByRole("alert").textContent).toBe("forbidden.message");
  expect(screen.queryByRole("tab")).toBeNull();
});

it("falls back to an accessible tab for an unknown deep link", async () => {
  state.currentPermissions = ["groups.read"];
  mount("/asset-management?tab=invalid");
  await screen.findByText("Groups content");
  expect(screen.getAllByRole("tab")).toHaveLength(1);
});
