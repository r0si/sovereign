import { describe, it, expect, vi, beforeEach } from "vitest";

// Desktop console: route transitions are disabled outright so page swaps are
// instant. The wrapper installed on `router.navigate` forces viewTransition to
// false for every non-history navigation; the test asserts that contract.
const { navigateCalls } = vi.hoisted(() => ({
  navigateCalls: [] as Array<{ to: unknown; options: Record<string, unknown> | undefined }>,
}));

vi.mock("react-router-dom", async () => {
  const actual = await vi.importActual<typeof import("react-router-dom")>("react-router-dom");
  return {
    ...actual,
    createBrowserRouter: () => ({
      routes: [],
      navigate: (to: unknown, options?: Record<string, unknown>) => {
        navigateCalls.push({ to, options });
        return Promise.resolve();
      },
    }),
  };
});

import { router } from "./router";

describe("route transitions are disabled", () => {
  beforeEach(() => {
    navigateCalls.length = 0;
  });

  it("forces viewTransition false for link-driven navigations", () => {
    router.navigate("/beacons", { viewTransition: undefined });
    expect(navigateCalls).toHaveLength(1);
    expect(navigateCalls[0].options?.viewTransition).toBe(false);
  });

  it("overrides an explicit opt-in with false", () => {
    router.navigate("/beacons", { viewTransition: true });
    expect(navigateCalls).toHaveLength(1);
    expect(navigateCalls[0].options?.viewTransition).toBe(false);
  });

  it("passes history deltas straight through", () => {
    router.navigate(-1);
    expect(navigateCalls).toHaveLength(1);
    expect(navigateCalls[0].to).toBe(-1);
  });
});
