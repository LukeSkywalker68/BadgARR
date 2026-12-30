import { useState } from "react";
import { design } from "./design";

// The theme: light or dark, or "device" (the default), which follows the
// device's setting through the CSS (prefers-color-scheme). A chosen theme
// is kept in this browser and set as <html data-theme>.

export type Theme = "device" | "light" | "dark";

export const THEMES: { id: Theme; label: string }[] = [
  { id: "device", label: "Device" },
  { id: "light", label: "Light" },
  { id: "dark", label: "Dark" },
];

const KEY = "badgarr.theme";

function stored(): Theme {
  try {
    const v = localStorage.getItem(KEY);
    return v === "light" || v === "dark" ? v : "device";
  } catch {
    return "device";
  }
}

/** The browser bar in the dark and the light theme. */
const BAR = { classic: ["#0e0a14", "#f7f5fa"], new: ["#05070f", "#f3f6fd"] };

/** applyTheme sets the page's theme, and the browser bar's colour to match. */
export function applyTheme(t: Theme = stored()) {
  const root = document.documentElement;
  if (t === "device") delete root.dataset.theme;
  else root.dataset.theme = t;
  const light = t === "light" || (t === "device" && matchMedia("(prefers-color-scheme: light)").matches);
  document.querySelector('meta[name="theme-color"]')?.setAttribute("content", BAR[design()][light ? 1 : 0]);
}

export function useTheme(): [Theme, (t: Theme) => void] {
  const [theme, set] = useState<Theme>(stored);
  return [
    theme,
    (t) => {
      try {
        if (t === "device") localStorage.removeItem(KEY);
        else localStorage.setItem(KEY, t);
      } catch {
        /* private mode: this page only */
      }
      applyTheme(t);
      set(t);
    },
  ];
}
