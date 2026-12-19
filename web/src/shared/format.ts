export function ago(iso?: string | null): string {
  if (!iso || iso.startsWith("0001-")) return "never";
  const s = (Date.now() - new Date(iso).getTime()) / 1000;
  if (s < 0) return until(iso);
  if (s < 60) return "just now";
  if (s < 3600) return `${Math.round(s / 60)} min ago`;
  if (s < 86400) return `${Math.round(s / 3600)} h ago`;
  const d = Math.round(s / 86400);
  return d === 1 ? "1 day ago" : `${d} days ago`;
}

export function until(iso?: string | null): string {
  if (!iso || iso.startsWith("0001-")) return "";
  const s = (new Date(iso).getTime() - Date.now()) / 1000;
  if (s <= 0) return "now";
  if (s < 60) return "in under a minute";
  if (s < 3600) return `in ${Math.round(s / 60)} min`;
  return `in ${Math.round(s / 3600)} h`;
}

export const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? "" : "s"}`;

export async function copyText(text: string, toast?: (t: string) => void, what = "Copied.") {
  try {
    await navigator.clipboard.writeText(text);
    toast?.(what);
  } catch {
    window.prompt("Copy this:", text);
  }
}

/** Nuvio colours are #AARRGGBB (or #RRGGBB). */
export function nuvioColor(c?: string): string {
  if (!c || c[0] !== "#") return "";
  const h = c.slice(1);
  if (h.length === 8) {
    const a = Number.parseInt(h.slice(0, 2), 16) / 255;
    const r = Number.parseInt(h.slice(2, 4), 16), g = Number.parseInt(h.slice(4, 6), 16), b = Number.parseInt(h.slice(6, 8), 16);
    return `rgba(${r},${g},${b},${a.toFixed(3)})`;
  }
  return /^[0-9a-f]{6}$/i.test(h) ? "#" + h : "";
}
