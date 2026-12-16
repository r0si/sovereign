export type Theme = "light" | "dark" | "system";

/** Desktop default: follow the Windows app theme unless the operator chose one. */
export const DEFAULT_THEME: Theme = "system";

export function resolveStoredTheme(saved: string | null | undefined): Theme {
  if (saved === "light" || saved === "dark" || saved === "system") return saved;
  return DEFAULT_THEME;
}
