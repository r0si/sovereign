import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const { getMock, postJsonMock, delMock, toastErrorMock, toastSuccessMock, tMock } = vi.hoisted(() => ({
  getMock: vi.fn(),
  postJsonMock: vi.fn(),
  delMock: vi.fn(),
  toastErrorMock: vi.fn(),
  toastSuccessMock: vi.fn(),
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
  toast: { error: vi.fn(), success: toastSuccessMock },
}));

import IntegrationsPage from "./IntegrationsPage";

describe("IntegrationsPage", () => {
  beforeEach(() => {
    getMock.mockReset();
    postJsonMock.mockReset();
    delMock.mockReset();
    toastErrorMock.mockReset();
    toastSuccessMock.mockReset();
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

  it("accepts an unwrapped successful test response and prevents duplicate clicks", async () => {
    getMock.mockResolvedValue({ integrations: [] });
    let complete!: (result: object) => void;
    postJsonMock.mockReturnValue(new Promise(resolve => { complete = resolve; }));
    render(<IntegrationsPage />);
    const send = await screen.findByRole("button", { name: "integrations.send_test" });
    fireEvent.click(send);
    fireEvent.click(send);
    expect(postJsonMock).toHaveBeenCalledTimes(1);
    expect((send as HTMLButtonElement).disabled).toBe(true);
    complete({});
    await waitFor(() => expect(toastSuccessMock).toHaveBeenCalledWith("integrations.toast.test_sent"));
    expect(screen.queryByText("integrations.test_failed")).toBeNull();
    expect((send as HTMLButtonElement).disabled).toBe(false);
  });

  it("recovers after a failed notification test without exposing the raw error", async () => {
    getMock.mockResolvedValue({ integrations: [] });
    postJsonMock.mockRejectedValueOnce(new Error("private upstream detail"));
    render(<IntegrationsPage />);
    const send = await screen.findByRole("button", { name: "integrations.send_test" });
    fireEvent.click(send);
    await screen.findByText("integrations.network_error");
    expect(screen.queryByText("private upstream detail")).toBeNull();
    expect((send as HTMLButtonElement).disabled).toBe(false);
    expect(toastSuccessMock).not.toHaveBeenCalled();
  });

  it("validates required name and url before submitting", async () => {
    getMock.mockResolvedValue({ integrations: [] });

    render(<IntegrationsPage />);

    const saveBtn = await screen.findByRole("button", { name: /integrations\.save/i });
    fireEvent.click(saveBtn);

    await waitFor(() => expect(screen.getByText("integrations.name_required")).toBeTruthy());
    const name = screen.getByLabelText("integrations.a11y_name");
    const url = screen.getByLabelText("integrations.webhook_url");
    expect(name.getAttribute("aria-describedby")).toBe("int-name-error");
    expect(url.getAttribute("aria-describedby")).toBe("int-url-error");
    expect(document.getElementById("int-url-error")?.textContent).toBe("integrations.url_required");
    fireEvent.change(name, { target: { value: "SOC Alerts" } });
    expect(name.hasAttribute("aria-describedby")).toBe(false);
    expect(screen.queryByText("integrations.name_required")).toBeNull();
    expect(screen.getByText("integrations.url_required")).toBeTruthy();
    expect(postJsonMock).not.toHaveBeenCalled();
  });

  it("masks the secret without changing the value submitted", async () => {
    getMock.mockResolvedValue({ integrations: [] });
    postJsonMock.mockResolvedValue({});
    render(<IntegrationsPage />);

    const secret = await screen.findByLabelText("integrations.a11y_secret");
    expect(secret.getAttribute("type")).toBe("password");
    fireEvent.change(secret, { target: { value: "test-only-secret" } });
    fireEvent.change(screen.getByLabelText("integrations.a11y_name"), { target: { value: "SOC Alerts" } });
    fireEvent.change(screen.getByLabelText("integrations.webhook_url"), { target: { value: "https://hooks.example.test/alerts" } });
    fireEvent.click(screen.getByRole("button", { name: /integrations\.save/i }));
    await waitFor(() => expect(postJsonMock).toHaveBeenCalledWith(
      expect.any(String), expect.objectContaining({ secret: "test-only-secret" }),
    ));
  });
});
