import type { StateCreator } from "zustand";
import type { AppStore, Density } from "./types";

interface UiSlice {
  sidebarCollapsed: boolean;
  isMobile: boolean;
  mobileMenuOpen: boolean;
  toggleSidebar: () => void;
  setMobileMenuOpen: (open: boolean) => void;
  setIsMobile: (mobile: boolean) => void;
  commandPaletteOpen: boolean;
  setCommandPaletteOpen: (open: boolean | ((v: boolean) => boolean)) => void;
  density: Density;
  setDensity: (d: Density) => void;
  focusMode: boolean;
  toggleFocusMode: () => void;
  setFocusMode: (b: boolean) => void;
  unreadNotifications: number;
  setUnreadNotifications: (n: number) => void;
}


function applyDensity(d: Density) {
  if (typeof document === "undefined") return;
  document.documentElement.setAttribute("data-density", d);
}
function applyFocus(on: boolean) {
  if (typeof document === "undefined") return;
  document.documentElement.setAttribute("data-focus", on ? "on" : "off");
}

export const createUiSlice: StateCreator<AppStore, [], [], UiSlice> = (set, get) => ({
  sidebarCollapsed: false,
  isMobile: false,
  mobileMenuOpen: false,
  commandPaletteOpen: false,
  density: "comfortable",
  focusMode: false,
  unreadNotifications: 0,

  toggleSidebar: () => {
    const { isMobile, mobileMenuOpen, sidebarCollapsed } = get();
    if (isMobile) set({ mobileMenuOpen: !mobileMenuOpen });
    else set({ sidebarCollapsed: !sidebarCollapsed });
  },

  setMobileMenuOpen: (open) => set({ mobileMenuOpen: open }),
  setIsMobile: (mobile) =>
    set({ isMobile: mobile, mobileMenuOpen: mobile ? false : get().mobileMenuOpen }),

  setCommandPaletteOpen: (open) =>
    set((state) => ({
      commandPaletteOpen: typeof open === "function" ? (open as (v: boolean) => boolean)(state.commandPaletteOpen) : open,
    })),

  setDensity: (d) => {
    applyDensity(d);
    set({ density: d });
  },
  toggleFocusMode: () => {
    const next = !get().focusMode;
    applyFocus(next);
    set({ focusMode: next });
  },
  setFocusMode: (b) => {
    applyFocus(b);
    set({ focusMode: b });
  },
  setUnreadNotifications: (n) => {
    const clamped = Number.isFinite(n) && n > 0 ? Math.floor(n) : 0;
    if (get().unreadNotifications !== clamped) set({ unreadNotifications: clamped });
  },
});