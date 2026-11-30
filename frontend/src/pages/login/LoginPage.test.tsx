import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import LoginPage from "./LoginPage";

vi.mock("@/components/TelemetryCollector", () => ({ default: () => null }));
vi.mock("@/lib/i18n", () => ({
  getLocale: () => "en",
  useI18n: () => ({ t: (key: string) => key }),
}));
vi.mock("@/lib/hooks/useErrorToast", () => ({ useErrorToast: () => ({ toastError: vi.fn() }) }));

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

function mount() {
  const fetcher = vi.fn(() => new Promise<Response>(() => {}));
  vi.stubGlobal("fetch", fetcher);
  render(<MemoryRouter><LoginPage /></MemoryRouter>);
  return fetcher;
}

it("links validation messages to the invalid login controls without submitting", () => {
  const fetcher = mount();
  fireEvent.click(screen.getByRole("button", { name: "login.sign_in" }));
  for (const field of ["username", "password"]) {
    const input = screen.getByLabelText(`login.${field}`);
    expect(input.getAttribute("aria-invalid")).toBe("true");
    const description = input.getAttribute("aria-describedby");
    expect(description).toBeTruthy();
    expect(document.getElementById(description!)?.textContent).toBe(`login.${field}_required`);
  }
  expect(fetcher).toHaveBeenCalledTimes(1); // health only
});

it("announces an in-progress login and prevents duplicate submission", () => {
  const fetcher = mount();
  const form = screen.getByRole("form", { name: "login.form_aria" });
  expect(form.getAttribute("aria-busy")).toBe("false");
  fireEvent.change(screen.getByLabelText("login.username"), { target: { value: "operator" } });
  fireEvent.change(screen.getByLabelText("login.password"), { target: { value: "test-password" } });
  fireEvent.submit(form);
  expect(form.getAttribute("aria-busy")).toBe("true");
  expect(screen.getByRole("button", { name: "login.signing_in" }).hasAttribute("disabled")).toBe(true);
  fireEvent.submit(form);
  expect(fetcher).toHaveBeenCalledTimes(2); // health + exactly one login
});
