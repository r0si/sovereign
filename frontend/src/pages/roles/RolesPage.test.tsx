import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";
import { useAppStore } from "@/lib/store";
const { getMock, postJsonMock, delMock, toastErrorMock, tMock } = vi.hoisted(() => ({
  getMock: vi.fn(),
  postJsonMock: vi.fn(),
  delMock: vi.fn(),
  toastErrorMock: vi.fn(),
  tMock: (key: string) => key,
}));

vi.mock("@/lib/api", () => ({
  api: {
    get: (...args: unknown[]) => getMock(...args),
    postJson: (...args: unknown[]) => postJsonMock(...args),
    del: (...args: unknown[]) => delMock(...args),
  },
  getRateLimitRetryAfter: () => 5,
}));

vi.mock("@/lib/i18n", () => ({
  useI18n: () => ({ t: tMock }),
  registerFragment: vi.fn(),
  getLocale: () => "en",
}));

vi.mock("@/components/ui/permission", () => ({
  Permission: ({ children }: { children: ReactNode }) => <>{children}</>,
}));

vi.mock("sonner", () => ({
  toast: { error: (...args: unknown[]) => toastErrorMock(...args), success: vi.fn() },
}));

import RolesPage from "./RolesPage";

describe("RolesPage", () => {
  beforeEach(() => {
    getMock.mockReset();
    postJsonMock.mockReset();
    delMock.mockReset();
    toastErrorMock.mockReset();
    useAppStore.setState({ currentUserRole: "admin", currentPermissions: ["roles.read", "roles.write"] });
  });

  it("renders custom roles and their permissions", async () => {
    // api.get returns the unwrapped payload, not the HTTP envelope.
    getMock.mockResolvedValue([
      {
        id: 1,
        name: "Auditor",
        description: "Read-only compliance reviewer",
        permissions: ["audit.read", "agents.read"],
        created_at: "2026-11-27T00:00:00Z",
        updated_at: "2026-11-27T00:00:00Z",
      },
    ]);

    render(<RolesPage />);

    await waitFor(() => expect(screen.getByText("Auditor")).toBeTruthy());
    expect(screen.getByText("Read-only compliance reviewer")).toBeTruthy();
    expect(screen.getByText("audit.read")).toBeTruthy();
  });

  it("shows a failed read instead of an empty list and recovers on retry", async () => {
    getMock.mockRejectedValueOnce(new Error("Failed to list roles"));
    getMock.mockResolvedValue([{ id: 2, name: "Recovered role", permissions: [] }]);

    render(<RolesPage />);

    await screen.findByRole("alert");
    expect(screen.queryByText("roles.empty")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "common.try_again" }));
    await screen.findByText("Recovered role");
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("shows empty state and opens the create role dialog", async () => {
    getMock.mockResolvedValue([]);

    render(<RolesPage />);

    await waitFor(() => expect(screen.getByRole("button", { name: /roles\.new_role/i })).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: /roles\.new_role/i }));
    await waitFor(() => expect(screen.getByText("roles.create_title")).toBeTruthy());
  });

  it("surfaces normalized error toast without unhandled rejection when role creation fails", async () => {
    getMock.mockResolvedValue([]);
    postJsonMock.mockRejectedValueOnce({ status: 403, message: "forbidden" });

    render(<RolesPage />);

    await waitFor(() => expect(screen.getByRole("button", { name: /roles\.new_role/i })).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: /roles\.new_role/i }));
    const nameInput = await screen.findByLabelText("roles.a11y_name");
    fireEvent.change(nameInput, { target: { value: "Operator" } });
    fireEvent.click(screen.getByRole("button", { name: /^roles\.create$/i }));

    await waitFor(() => expect(toastErrorMock).toHaveBeenCalled());
  });
});
