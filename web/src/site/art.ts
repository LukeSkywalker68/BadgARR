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

/** fallback swaps a drawn badge for its own image when drawing failed. */
export function fallback(raw: string) {
  return (e: React.SyntheticEvent<HTMLImageElement>) => {
    const img = e.currentTarget;
    if (img.dataset.raw !== "1") {
      img.dataset.raw = "1";
      img.src = raw;
    }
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
