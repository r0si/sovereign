import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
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
  registerFragment: vi.fn(),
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

import OpsecPage from "./OpsecPage";

describe("OpsecPage", () => {
  beforeEach(() => {
    getMock.mockReset();
    postJsonMock.mockReset();
    putJsonMock.mockReset();
    delMock.mockReset();
    toastErrorMock.mockReset();
  });

  it("renders OPSEC rules and circuit-breaker tab trigger", async () => {
    getMock.mockImplementation((url: string) => {
      if (url.includes("/rules")) {
        return Promise.resolve({
          rules: [
            {
              id: 1,
              name: "Block destructive shell",
              description: "Require approval for high-risk actions",
              risk_level: 3,
              default_action: 2,
              enabled: true,
              created_at: "2026-12-01T00:00:00Z",
            },
          ],
        });
      }
      if (url.includes("/history")) return Promise.resolve({ history: [] });
      return Promise.resolve({ stats: { total: 1, blocked: 0, warned: 1, allowed: 0 } });
    });

    render(
      <MemoryRouter>
        <OpsecPage />
      </MemoryRouter>,
    );

    await waitFor(() => expect(screen.getByText("Block destructive shell")).toBeTruthy());
    expect(screen.getByRole("tab", { name: /nav\.circuit_breaker/i })).toBeTruthy();
  });

  it("surfaces normalized error via toastError when saving a rule fails", async () => {
    getMock.mockResolvedValue({ rules: [], history: [], stats: {} });
    const err = { status: 403, message: "forbidden" };
    postJsonMock.mockRejectedValueOnce(err);

    render(
      <MemoryRouter>
        <OpsecPage />
      </MemoryRouter>,
    );

    await waitFor(() => expect(screen.getByRole("button", { name: /opsec\.new_rule/i })).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: /opsec\.new_rule/i }));
    const nameInput = await screen.findByLabelText("opsec.field_rule_name");
    fireEvent.change(nameInput, { target: { value: "Strict Guard" } });
    fireEvent.click(screen.getByRole("button", { name: /^opsec\.save_rule$/i }));

    await waitFor(() => expect(toastErrorMock).toHaveBeenCalledWith(err, "opsec.toast.save_failed"));
  });
});
