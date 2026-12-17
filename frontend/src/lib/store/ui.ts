import type { StateCreator } from "zustand";
import type { AppStore, Density } from "./types";

interface UiSlice {
  sidebarCollapsed: boolean;
  isMobile: boolean;
  mobileMenuOpen: boolean;
  toggleSidebar: () => void;
  setMobileMenuOpen: (open: boolean) => void;
  setIsMobile: (mobile: boolean) => void;
  density: Density;
  setDensity: (d: Density) => void;
}


function applyDensity(d: Density) {
  if (typeof document === "undefined") return;
  document.documentElement.setAttribute("data-density", d);
}

export const createUiSlice: StateCreator<AppStore, [], [], UiSlice> = (set, get) => ({
  sidebarCollapsed: false,
  isMobile: false,
  mobileMenuOpen: false,
  density: "comfortable",

  toggleSidebar: () => {
    const { isMobile, mobileMenuOpen, sidebarCollapsed } = get();
    if (isMobile) set({ mobileMenuOpen: !mobileMenuOpen });
    else set({ sidebarCollapsed: !sidebarCollapsed });
  },

  setMobileMenuOpen: (open) => set({ mobileMenuOpen: open }),
  setIsMobile: (mobile) =>
    set({ isMobile: mobile, mobileMenuOpen: mobile ? false : get().mobileMenuOpen }),

  setDensity: (d) => {
    applyDensity(d);
    set({ density: d });
  },
});
