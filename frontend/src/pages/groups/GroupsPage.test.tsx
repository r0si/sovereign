import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

const { getMock, postJsonMock, putJsonMock, delMock, toastErrorMock, tMock } = vi.hoisted(() => ({
  getMock: vi.fn(),
  postJsonMock: vi.fn(),
  putJsonMock: vi.fn(),
  delMock: vi.fn(),
  toastErrorMock: vi.fn(),
  tMock: (key: string) => key,
}));

vi.mock("@/lib/api", () => ({
  api: {
    get: (...args: unknown[]) => getMock(...args),
    postJson: (...args: unknown[]) => postJsonMock(...args),
    putJson: (...args: unknown[]) => putJsonMock(...args),
    del: (...args: unknown[]) => delMock(...args),
  },
  getRateLimitRetryAfter: () => 5,
}));

vi.mock("@/lib/i18n", () => ({
  useI18n: () => ({ t: tMock }),
  getLocale: () => "en",
}));

vi.mock("@/lib/hooks/useErrorToast", () => ({
  useErrorToast: () => ({ toastError: toastErrorMock, warnError: vi.fn() }),
}));

vi.mock("@/components/ui/permission", () => ({
  Permission: ({ children }: { children: ReactNode }) => <>{children}</>,
}));

vi.mock("sonner", () => ({
  toast: { error: vi.fn(), success: vi.fn() },
}));

import GroupsPage from "./GroupsPage";

describe("GroupsPage", () => {
  beforeEach(() => {
    getMock.mockReset();
    postJsonMock.mockReset();
    putJsonMock.mockReset();
    delMock.mockReset();
    toastErrorMock.mockReset();
  });

  it("renders group hierarchy and opens create dialog", async () => {
    getMock.mockResolvedValue({
      groups: [
        {
          id: "g1",
          name: "DMZ Servers",
          description: "External web tier",
          color: "var(--primary)",
          parent_id: "",
          agent_count: 2,
          child_count: 0,
          created_at: "2026-12-01T00:00:00Z",
          updated_at: "2026-12-01T00:00:00Z",
        },
      ],
    });

    render(<GroupsPage />);

    await waitFor(() => expect(screen.getByText("DMZ Servers")).toBeTruthy());
    expect(screen.getByText("External web tier")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: /groups\.new/i }));
    await waitFor(() => expect(screen.getByText("groups.dialog_create")).toBeTruthy());
  });

  it("surfaces normalized error via toastError when saving a group fails", async () => {
    getMock.mockResolvedValue({ groups: [] });
    const err = { status: 403, message: "forbidden" };
    postJsonMock.mockRejectedValueOnce(err);

    render(<GroupsPage />);

    await waitFor(() => expect(screen.getByText("groups.empty")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: /groups\.new/i }));
    const nameInput = await screen.findByLabelText("groups.a11y_name");
    fireEvent.change(nameInput, { target: { value: "Prod" } });
    fireEvent.click(screen.getByRole("button", { name: /^groups\.create_btn$/i }));

    await waitFor(() => expect(toastErrorMock).toHaveBeenCalledWith(err, "groups.toast.save_failed"));
  });
});
