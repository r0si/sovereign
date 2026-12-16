export type Theme = "light" | "dark" | "system";

/** Dark-first default for the operator console. Explicitly saved preferences are preserved. */
export const DEFAULT_THEME: Theme = "dark";

export function resolveStoredTheme(saved: string | null | undefined): Theme {
  if (saved === "light" || saved === "dark" || saved === "system") return saved;
  return DEFAULT_THEME;
}
