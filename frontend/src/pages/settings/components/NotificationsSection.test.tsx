import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const { get, postJson, success, toastError, t } = vi.hoisted(() => ({
  get: vi.fn(), postJson: vi.fn(), success: vi.fn(), toastError: vi.fn(),
  t: (key: string) => key,
}));
vi.mock("@/lib/api", () => ({ api: { get, postJson } }));
vi.mock("sonner", () => ({ toast: { success, error: vi.fn() } }));
vi.mock("@/lib/i18n", () => ({ useI18n: () => ({ t }) }));
vi.mock("@/lib/hooks/useErrorToast", () => ({ useErrorToast: () => ({ toastError }) }));
vi.mock("./NotificationRoutesCard", () => ({ default: () => null }));

import NotificationsSection from "./NotificationsSection";

describe("NotificationsSection response handling", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    get.mockResolvedValue({ notifications: [{
      type: "generic", name: "SOC webhook", url: "https://example.test/hook", secret: "",
      to: "", smtp_host: "", smtp_port: 587, smtp_user: "", smtp_pass: "", from: "", enabled: true,
    }] });
  });

  it("loads the unwrapped configured targets and accepts an empty successful test payload", async () => {
    postJson.mockResolvedValue({});
    render(<NotificationsSection />);
    await screen.findByDisplayValue("SOC webhook");
    fireEvent.click(screen.getByRole("button", { name: "settings.notifications.test" }));
    await waitFor(() => expect(success).toHaveBeenCalledWith("settings.toast.test_notification_sent"));
    expect(toastError).not.toHaveBeenCalled();
  });

  it("reports delivery failures without claiming success", async () => {
    const failure = new Error("delivery failed");
    postJson.mockRejectedValue(failure);
    render(<NotificationsSection />);
    await screen.findByDisplayValue("SOC webhook");
    fireEvent.click(screen.getByRole("button", { name: "settings.notifications.test" }));
    await waitFor(() => expect(toastError).toHaveBeenCalledWith(failure, "settings.toast.test_failed"));
    expect(success).not.toHaveBeenCalled();
  });
});
