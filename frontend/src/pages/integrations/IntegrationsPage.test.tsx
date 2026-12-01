import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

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
  getLocale: () => "en",
}));

vi.mock("@/lib/hooks/useErrorToast", () => ({
  useErrorToast: () => ({ toastError: toastErrorMock, warnError: vi.fn() }),
}));

vi.mock("sonner", () => ({
  toast: { error: vi.fn(), success: vi.fn() },
}));

import IntegrationsPage from "./IntegrationsPage";

describe("IntegrationsPage", () => {
  beforeEach(() => {
    getMock.mockReset();
    postJsonMock.mockReset();
    delMock.mockReset();
    toastErrorMock.mockReset();
  });

  it("renders configured integrations", async () => {
    getMock.mockResolvedValue({
      integrations: [
        {
          id: 1,
          type: "slack",
          name: "SOC Alerts",
          enabled: true,
          endpoint: "https://hooks.slack.example/abc",
          event_count: 14,
          last_trigger: "2026-12-01T10:00:00Z",
          status: "active",
        },
      ],
    });

    render(<IntegrationsPage />);

    await waitFor(() => expect(screen.getByText("SOC Alerts")).toBeTruthy());
  });

  it("validates required name and url before submitting", async () => {
    getMock.mockResolvedValue({ integrations: [] });

    render(<IntegrationsPage />);

    const saveBtn = await screen.findByRole("button", { name: /integrations\.save/i });
    fireEvent.click(saveBtn);

    await waitFor(() => expect(screen.getByText("integrations.name_required")).toBeTruthy());
    expect(postJsonMock).not.toHaveBeenCalled();
  });
});
