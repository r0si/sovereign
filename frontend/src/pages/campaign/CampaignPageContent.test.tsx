import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";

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
    putJson: vi.fn(),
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

import CampaignPageContent from "./CampaignPageContent";

describe("CampaignPageContent", () => {
  beforeEach(() => {
    getMock.mockReset();
    postJsonMock.mockReset();
    delMock.mockReset();
    toastErrorMock.mockReset();
  });

  it("renders campaigns list alongside ATT&CK and Phishing tabs", async () => {
    getMock.mockResolvedValue([
      {
        id: "1",
        name: "Q4 Purple Team",
        description: "Authorized validation exercise",
        status: "active",
        agents: ["a1"],
        created_at: "2026-12-01T00:00:00Z",
      },
    ]);

    render(<CampaignPageContent />);

    await waitFor(() => expect(screen.getByText("Q4 Purple Team")).toBeTruthy());
    expect(screen.getByRole("tab", { name: /nav\.attack/i })).toBeTruthy();
    expect(screen.getByRole("tab", { name: /nav\.phishing/i })).toBeTruthy();
  });

  it("opens create campaign dialog and submits to API", async () => {
    getMock.mockResolvedValue({ campaigns: [] });
    postJsonMock.mockResolvedValueOnce({ id: 2, name: "Blue Exercise" });

    render(<CampaignPageContent />);

    await waitFor(() => expect(screen.getByRole("button", { name: /campaign\.new/i })).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: /campaign\.new/i }));
    const nameInput = await screen.findByLabelText("campaign.a11y_name");
    fireEvent.change(nameInput, { target: { value: "Blue Exercise" } });
    fireEvent.click(screen.getByRole("button", { name: /^common\.create$/i }));

    await waitFor(() => expect(postJsonMock).toHaveBeenCalled());
  });
});
