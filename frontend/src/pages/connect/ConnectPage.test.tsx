import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import ConnectPage from "./ConnectPage";

const mockNavigate = vi.fn();
vi.mock("react-router-dom", async () => {
  const actual = await vi.importActual<typeof import("react-router-dom")>("react-router-dom");
  return { ...actual, useNavigate: () => mockNavigate };
});

vi.mock("@/lib/i18n", () => ({
  useI18n: () => ({ locale: "en", t: (k: string) => k }),
}));

const mockPost = vi.fn().mockResolvedValue({});
vi.mock("@/lib/api", () => ({
  api: { post: (...args: unknown[]) => mockPost(...args) },
}));

describe("ConnectPage", () => {
  beforeEach(() => {
    mockNavigate.mockReset();
    mockPost.mockReset().mockResolvedValue({});
    (window as Window & { go?: unknown }).go = {
      main: {
        App: {
          ListProfiles: vi.fn().mockResolvedValue([
            {
              id: "p1",
              name: "VPS-Prod",
              url: "https://203.0.113.10:8000",
              tlsMode: "pin",
              certFingerprint: "AA:BB",
              rememberPassword: false,
              hasSavedPassword: false,
              lastConnectedAt: "",
            },
          ]),
          GetDesktopPrefs: vi.fn().mockResolvedValue({ minimizeToTray: false, notifyOnNewBeacon: true }),
          ProbeServer: vi.fn().mockResolvedValue({
            reachable: true,
            status: 200,
            cert: {
              fingerprint: "CC:DD:EE",
              subject: "CN=sovereign",
              issuer: "CN=sovereign",
              notBefore: "2026-01-01T00:00:00Z",
              notAfter: "2027-01-01T00:00:00Z",
            },
          }),
          SaveProfile: vi.fn().mockImplementation((input) => Promise.resolve({ ...input, id: input.id || "p-new" })),
          ConnectProfile: vi.fn().mockResolvedValue({
            state: {
              connected: true,
              profileId: "p1",
              profileName: "VPS-Prod",
              serverUrl: "https://203.0.113.10:8000",
              tlsMode: "pin",
              proxyBaseUrl: "http://127.0.0.1:50000",
            },
          }),
          DeleteProfile: vi.fn().mockResolvedValue(undefined),
          SetDesktopPrefs: vi.fn().mockResolvedValue(undefined),
        },
      },
    };
  });

  afterEach(() => {
    delete (window as Window & { go?: unknown }).go;
  });

  it("loads saved profiles, probes TOFU cert, pins it, and connects", async () => {
    render(
      <MemoryRouter>
        <ConnectPage />
      </MemoryRouter>,
    );

    expect(await screen.findByText("VPS-Prod")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: /Probe/i }));
    expect(await screen.findByText("CC:DD:EE")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: /Trust & Pin Fingerprint/i }));
    fireEvent.change(screen.getByLabelText(/Admin Password/i), { target: { value: "Adm1nPass!" } });
    fireEvent.click(screen.getByRole("button", { name: /Connect & Sign In/i }));

    await waitFor(() => {
      expect(mockPost).toHaveBeenCalledWith("/api/login", { username: "admin", password: "Adm1nPass!", remember_me: "" });
      expect(mockNavigate).toHaveBeenCalledWith("/dashboard", { replace: true });
    });
  });
});
