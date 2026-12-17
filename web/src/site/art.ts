import { useEffect, useState } from "react";
import type { Filter, Look, Plate } from "./types";

/** The standard look: every badge one size (FR Glass), bare logos on the
 * pack's own plate. */
export const STANDARD: Look = { standard: true, plate: "pack", border: "pack", shape: "rounded" };

export const plateOf = (f: Filter): Plate | undefined =>
  f.tagColor || f.borderColor || f.tagStyle ? { fill: f.tagColor, border: f.borderColor, style: f.tagStyle } : undefined;

/** artURL is the badge image drawn the way Silo will get it. SVG and data
 * images stay as they are (the server cannot draw them). */
export function artURL(imageURL: string, plate: Plate | undefined, look: Look | null | undefined): string {
  if (!look?.standard || !/^https?:\/\//.test(imageURL) || /\.svg($|[?#])/i.test(imageURL)) return imageURL;
  const q = new URLSearchParams({ u: imageURL });
  if (plate?.fill) q.set("f", plate.fill);
  if (plate?.border) q.set("b", plate.border);
  if (plate?.style) q.set("s", plate.style);
  if (look.plate) q.set("plate", look.plate);
  if (look.border) q.set("border", look.border);
  if (look.shape) q.set("shape", look.shape);
  return "/api/badge-art?" + q.toString();
}

/** fallback swaps a drawn badge for its own image when drawing failed. It
 * checks the address that failed, not a flag on the element: an element
 * reused for another look falls back again, and raw failing stops there. */
export function fallback(raw: string) {
  return (e: React.SyntheticEvent<HTMLImageElement>) => {
    const img = e.currentTarget;
    if (img.getAttribute("src") !== raw) img.src = raw;
  };
}

// Recolouring: a colour that matches a template colour takes the new one,
// keeping its own transparency (Nuvio colours are #AARRGGBB or #RRGGBB).
export function recolor(c: string | undefined, swap: Record<string, string>): string | undefined {
  if (!c) return c;
  const h = c.replace("#", "").toUpperCase();
  const rgb = h.length === 8 ? h.slice(2) : h, alpha = h.length === 8 ? h.slice(0, 2) : "";
  const to = swap["#" + rgb];
  return to ? "#" + alpha + to.replace("#", "").toUpperCase() : c;
}

// Made badges (and SVG badges drawn to PNG) live in the profile as data:
// URIs; the server draws them the way Silo will get them.
const made = new Map<string, string>(); // a drawing's address, "" while it is drawn
const failedAt = new Map<string, number>(); // when drawing it last failed
const waiting = new Set<() => void>();
// A drawing that failed shows the image as it is, and is tried again at a
// redraw after this long (never at once, which could loop while the server is down).
const RETRY_AFTER = 60_000;

export const isMade = (u: string) => u.startsWith("data:image/png");

function madeArt(data: string, plate: Plate | undefined, look: Look): string {
  const key = [look.plate, look.border, look.shape, plate?.fill, plate?.border, plate?.style, data].join("|");
  const got = made.get(key);
  if (got !== undefined) return got || data;
  const failed = failedAt.get(key);
  if (failed !== undefined && Date.now() - failed < RETRY_AFTER) return data;
  made.set(key, "");
  fetch("/api/badge-art", {
    method: "POST", credentials: "same-origin", headers: { "Content-Type": "application/json", "X-Badgarr": "1" },
    body: JSON.stringify({ image: data, plate, look }),
  })
    .then((r) => (r.ok ? r.blob() : Promise.reject(new Error("badge art: HTTP " + r.status))))
    .then((b) => {
      made.set(key, URL.createObjectURL(b));
      failedAt.delete(key);
    })
    .catch(() => {
      made.delete(key);
      failedAt.set(key, Date.now());
    })
    .finally(() => waiting.forEach((f) => f()));
  return data;
}

/** artSrc is an assignment's image as Silo will get it. */
export function artSrc(a: { imageURL: string; imageData?: string; plate?: Plate }, look: Look | null | undefined): string {
  const data = a.imageData || (isMade(a.imageURL) ? a.imageURL : "");
  if (!data) return artURL(a.imageURL, a.plate, look);
  return look?.standard ? madeArt(data, a.plate, look) : data;
}

/** useArtRedraw re-renders the page when a made badge's drawing arrives. */
export function useArtRedraw() {
  const [, tick] = useState(0);
  useEffect(() => {
    const f = () => tick((n) => n + 1);
    waiting.add(f);
    return () => {
      waiting.delete(f);
    };
  }, []);
}
