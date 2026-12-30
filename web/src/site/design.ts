import { useSyncExternalStore } from "react";

// The design: Classic (the default) or New, kept in this browser and set as
// <html data-design>. New's styles and fonts load only where it is on.

export type Design = "classic" | "new";

export const DESIGNS: { id: Design; label: string }[] = [
  { id: "classic", label: "Classic" },
  { id: "new", label: "New" },
];

const KEY = "badgarr.design";

function stored(): Design {
  try {
    return localStorage.getItem(KEY) === "new" ? "new" : "classic";
  } catch {
    return "classic";
  }
}

let current = stored();
const watching = new Set<() => void>();

/** design is the one in use now. */
export const design = () => current;

/** applyDesign puts the design on the page; New once its styles are there. */
export async function applyDesign() {
  const root = document.documentElement;
  if (current === "new") {
    await import("./new/new.css");
    root.dataset.design = "new";
  } else delete root.dataset.design;
}

export async function setDesign(d: Design) {
  current = d;
  try {
    if (d === "new") localStorage.setItem(KEY, d);
    else localStorage.removeItem(KEY);
  } catch {
    /* private mode: this page only */
  }
  await applyDesign();
  for (const tell of watching) tell();
}

export function useDesign(): Design {
  return useSyncExternalStore((tell) => {
    watching.add(tell);
    return () => watching.delete(tell);
  }, design);
}
