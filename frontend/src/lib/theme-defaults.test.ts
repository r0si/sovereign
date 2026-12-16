import { describe, expect, it } from "vitest";
import { DEFAULT_THEME, resolveStoredTheme } from "./theme-defaults";

describe("resolveStoredTheme", () => {
  it("defaults missing storage to the system theme", () => {
    expect(DEFAULT_THEME).toBe("system");
    expect(resolveStoredTheme(null)).toBe("system");
    expect(resolveStoredTheme(undefined)).toBe("system");
    expect(resolveStoredTheme("")).toBe("system");
    expect(resolveStoredTheme("nope")).toBe("system");
  });

  it("preserves an explicit user choice", () => {
    expect(resolveStoredTheme("light")).toBe("light");
    expect(resolveStoredTheme("system")).toBe("system");
    expect(resolveStoredTheme("dark")).toBe("dark");
  });
});
