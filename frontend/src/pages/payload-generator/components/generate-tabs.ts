export const GENERATE_TABS = ["payload", "profiles"] as const;
export type GenerateTab = (typeof GENERATE_TABS)[number];
