import { profileBody, type Assignment, type MappingRow, type ProfileData, type RatingBadge, type RatingSetting } from "./types";
import { api } from "./state";
import { STANDARD } from "./art";

// SVG badges: Silo takes PNG, JPEG and WebP only, and SVG badges often carry
// text only a browser draws well, so they are drawn to PNG here.
export const isSvgUrl = (u: string) => /^data:image\/svg/i.test(u) || /\.svg$/i.test(String(u).split(/[?#]/)[0]);
const MAX_W = 600, MAX_H = 160;

/** inlineSvg reads the SVG inside a data: address (base64 or %-encoded). */
function inlineSvg(url: string): string {
  const comma = url.indexOf(",");
  try {
    if (comma < 0) throw new Error();
    const meta = url.slice(5, comma), body = url.slice(comma + 1);
    if (!/;base64$/i.test(meta)) return decodeURIComponent(body);
    const bin = atob(body.replace(/\s+/g, ""));
    return new TextDecoder().decode(Uint8Array.from(bin, (c) => c.charCodeAt(0)));
  } catch {
    throw new Error("not a readable SVG image");
  }
}

/** svgText is the SVG at url: inline ones are read here, others are
 * downloaded through the server (the page may only connect to itself). */
async function svgText(url: string): Promise<string> {
  if (/^data:/i.test(url)) return inlineSvg(url);
  const res = await fetch("/api/image?url=" + encodeURIComponent(url), { credentials: "same-origin" });
  if (!res.ok) {
    let msg = `download failed (${res.status})`;
    try {
      msg = (await res.json()).error || msg;
    } catch {
      /* keep */
    }
    throw new Error(msg);
  }
  return res.text();
}

export async function svgToPng(url: string): Promise<string> {
  const doc = new DOMParser().parseFromString(await svgText(url), "image/svg+xml");
  const svg = doc.documentElement;
  if (!svg || svg.nodeName.toLowerCase() !== "svg") throw new Error("not a readable SVG image");
  const vb = (svg.getAttribute("viewBox") || "").trim().split(/[\s,]+/).map(Number);
  const w = Number.parseFloat(svg.getAttribute("width") || "") || vb[2] || 300;
  const h = Number.parseFloat(svg.getAttribute("height") || "") || vb[3] || 100;
  if (!svg.getAttribute("viewBox")) svg.setAttribute("viewBox", `0 0 ${w} ${h}`);
  const scale = Math.min(MAX_W / w, MAX_H / h);
  const cw = Math.max(1, Math.round(w * scale)), ch = Math.max(1, Math.round(h * scale));
  svg.setAttribute("width", String(cw));
  svg.setAttribute("height", String(ch));
  const blobUrl = URL.createObjectURL(new Blob([new XMLSerializer().serializeToString(svg)], { type: "image/svg+xml" }));
  try {
    const img = await new Promise<HTMLImageElement>((resolve, reject) => {
      const el = new Image();
      el.onload = () => resolve(el);
      el.onerror = () => reject(new Error("the browser could not draw this SVG"));
      el.src = blobUrl;
    });
    const canvas = document.createElement("canvas");
    canvas.width = cw;
    canvas.height = ch;
    canvas.getContext("2d")!.drawImage(img, 0, 0, cw, ch);
    return canvas.toDataURL("image/png");
  } finally {
    URL.revokeObjectURL(blobUrl);
  }
}

/** withPngs gives every SVG badge a PNG copy; failures are reported, and
 * Silo then shows its own text badge for that value. An SVG inside the
 * address (data:) becomes the PNG itself, as the server takes no other
 * data: image. Each address is drawn (or fails) once per call. It changes
 * the assignments in place, and removes inline SVGs it could not draw. */
export async function withPngs(assignments: Assignment[], progress?: (t: string) => void): Promise<string[]> {
  const failed: string[] = [];
  const cache = new Map<string, Promise<string>>();
  const svgs = assignments.filter((a) => isSvgUrl(a.imageURL) && !a.imageData);
  let n = 0;
  for (const a of svgs) {
    progress?.(`Drawing SVG badges as PNG: ${++n} of ${svgs.length}…`);
    const src = a.imageURL;
    let png = cache.get(src);
    if (!png) cache.set(src, (png = svgToPng(src)));
    try {
      const data = await png;
      if (/^data:/i.test(src)) {
        a.imageURL = data;
        delete a.imageData;
      } else a.imageData = data;
    } catch (e) {
      failed.push(`${a.name}: ${e instanceof Error ? e.message : e}`);
    }
  }
  // An inline SVG that could not be drawn would make the server refuse the
  // whole profile: it is left out, and Silo shows its text badge there.
  for (let i = assignments.length - 1; i >= 0; i--) if (/^data:image\/svg/i.test(assignments[i].imageURL)) assignments.splice(i, 1);
  return failed;
}

/** withRatingLogos gives each shown rating badge whose logo is an SVG the
 * PNG the browser draws of it, as Silo takes no SVG, and drops drawings the
 * other logos do not need. It returns a new list, and throws when a logo
 * cannot be drawn, so no profile is saved with a logo the plug-in cannot
 * upload. */
export async function withRatingLogos(ratings: RatingSetting[], badges: RatingBadge[], progress?: (t: string) => void): Promise<RatingSetting[]> {
  const out: RatingSetting[] = [];
  for (const r of ratings) {
    const logo = badges.find((b) => b.id === r.id)?.logos.find((l) => l.key === r.logo);
    if (!logo?.svg) {
      out.push({ id: r.id, enabled: r.enabled, position: r.position, logo: r.logo });
    } else if (r.imageData || !r.enabled) {
      out.push(r);
    } else {
      progress?.(`Drawing the ${logo.name} as PNG…`);
      try {
        out.push({ ...r, imageData: await svgToPng(logo.url) });
      } catch (e) {
        throw new Error(`The ${logo.name} could not be drawn: ${e instanceof Error ? e.message : String(e)}`);
      }
    }
  }
  return out;
}

/** defaultRatings is every rating badge, off, with its first logo. */
export function defaultRatings(badges: RatingBadge[]): RatingSetting[] {
  return badges.map((b) => ({ id: b.id, enabled: false, position: b.defaultPosition, logo: b.logos[0]?.key || "" }));
}

/** profileFromPack maps a pack and saves it as a new profile; base gives
 * its other settings (badge size, ratings, options). */
export async function profileFromPack(url: string, name: string, toast: (t: string) => void, base: Partial<ProfileData> = {}): Promise<number> {
  const m = await api.post<{ rows: MappingRow[] }>("/api/mapping", { url });
  const assignments: Assignment[] = [];
  for (const row of m.rows) for (const target of row.targets || []) assignments.push({ target, name: row.name, imageURL: row.imageURL, plate: row.plate });
  if (!assignments.length) throw new Error("No badge in this pack fits a Silo badge value, so there is nothing to send to Silo.");
  const failed = await withPngs(assignments, toast);
  // New profiles draw every badge the standard way (FR Glass size).
  const saved = await api.post<{ id: number }>("/api/profiles", profileBody(name, url, name,
    { enableBadges: true, replaceExisting: true, fillCombined: true, badgeSize: 0, manageRatings: false, ratings: [], look: STANDARD, ...base, assignments }));
  toast(failed.length ? `Profile made. ${failed.length} SVG badge(s) could not be drawn.` : "Profile made.");
  return saved.id;
}
