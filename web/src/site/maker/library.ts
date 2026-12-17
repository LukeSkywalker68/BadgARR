// What the badge maker can put on a badge besides text: badges from the packs
// listed on nuviobadges.com, logos, icons and flags, and where each comes from.
import { H, addIconPath, draw, fontsReady, type Design } from "./draw";
import { templateById } from "./templates";

export type Weight = "regular" | "bold" | "fill";
export type IconRow = [string, string, string]; // name, search words, SVG path

const iconSets: Partial<Record<Weight, Promise<IconRow[]>>> = {};

/** loadIcons downloads one weight of the Phosphor icons and lets draw() use them. */
export function loadIcons(w: Weight): Promise<IconRow[]> {
  return (iconSets[w] ||= (w === "fill" ? import("virtual:phosphor/fill") : w === "bold" ? import("virtual:phosphor/bold") : import("virtual:phosphor/regular"))
    .then((m) => {
      for (const [name, , d] of m.default) addIconPath(`ph:${w}/${name}`, d);
      return m.default;
    })
    .catch((e) => {
      delete iconSets[w];
      throw e;
    }));
}

/** iconReady waits for the design's icon when it is a Phosphor icon. */
export async function iconReady(d: Design) {
  const m = /^ph:(regular|bold|fill)\//.exec(d.ic);
  if (m) await loadIcons(m[1] as Weight).catch(() => undefined);
}

export const flags = () => import("./flags");

// FR Badges' "Logo Only" set: streaming service logos without a plate.
const FR_RAW = "https://raw.githubusercontent.com/farizmohd70/FR-Badges/main/Badges-Logo-Only/";
export const LOGOS: { name: string; url: string }[] = (
  [
    ["adultswim", "Adult Swim"], ["aha", "aha"], ["appletv", "Apple TV"], ["binge", "Binge"], ["canal", "Canal+"], ["ch4", "Channel 4"],
    ["crave", "Crave"], ["criterion-ch", "Criterion Channel"], ["crunchyroll", "Crunchyroll"], ["curiosity", "CuriosityStream"], ["discovery", "Discovery+"],
    ["disney", "Disney+"], ["foxtel", "Foxtel"], ["freevee", "Freevee"], ["hidive", "HIDIVE"], ["hoichoi", "hoichoi"], ["hulu", "Hulu"],
    ["iplayer", "BBC iPlayer"], ["iqiyi", "iQIYI"], ["itvx", "ITVX"], ["jiocinema", "JioCinema"], ["jiohotstar", "JioHotstar"], ["lionsgate", "Lionsgate+"],
    ["max", "Max"], ["movistar", "Movistar+"], ["mubi", "MUBI"], ["netflix", "Netflix"], ["paramount", "Paramount+"], ["peacock", "Peacock"],
    ["pluto", "Pluto TV"], ["prime", "Prime Video"], ["rakuten", "Rakuten TV"], ["shahid", "Shahid"], ["shudder", "Shudder"], ["skyshowtime", "SkyShowtime"],
    ["sonyliv", "Sony LIV"], ["stan", "Stan"], ["starz", "Starz"], ["sunnxt", "Sun NXT"], ["tubi", "Tubi"], ["viu", "Viu"], ["voot", "Voot"],
    ["wetv", "WeTV"], ["wowtv", "WOW"], ["youtube", "YouTube"], ["zee5", "ZEE5"],
  ] as const
).map(([f, name]) => ({ name, url: FR_RAW + f + ".png" }));

/** Badge sites with their own maker, template editor or studio. */
export const EDITORS: { name: string; url: string; what: string }[] = [
  { name: "FR Badges maker", url: "https://farizmohd70.github.io/FR-Badges/make.html", what: "The maker this one is based on, plus a style-pack maker and a library of every FR badge. MIT." },
  { name: "Badge Kit", url: "https://github.com/jyotiprakash101/nuvio-badge-kit/blob/main/source/README.md", what: "Rebuild its 13 looks from source. Icons by Phosphor, flags by flag-icons, fonts Geist, Archivo and Noto Sans. MIT." },
  { name: "Badger", url: "https://nintle.github.io/Badger/", what: "Community templates and a badge editor: fill, border, logo tint, brightness and padding." },
  { name: "Xperience Badge Studio", url: "https://xperience-app.com/", what: "Curated badge sets you can recolour, reorder and publish. Needs an Xperience account." },
  { name: "Fusion Widget Manager", url: "https://nobnobz.github.io/fusion-widget-manager/", what: "Edits Fusion widget setups." },
  { name: "Omni Snapshot Editor", url: "https://nobnobz.github.io/omni-snapshot-editor/", what: "Edits Omni setups, including their badge patterns." },
  { name: "Master System", url: "https://jayedanik.github.io/nuvio-master-badge-system/", what: "Browse its themes and badges." },
  { name: "Weebzone", url: "https://github.com/weebzone/nuvio-badges", what: "Ten looks, including Classic: the kingsizew images with the player fix." },
  { name: "kingsizew badges", url: "https://github.com/kingsizew/badges", what: "The original images, sorted by kind." },
  { name: "nuviobadges.com sources", url: "https://nuviobadges.com/sources.html", what: "Every source and pack, with a preview and editor for each." },
];

// ---------- pictures

// A picture that is the whole badge: no text, no plate (Silo's plate for the
// pack still goes behind it, as with the pack's own badges).
export const WHOLE: Partial<Design> = { txt: "", t2: "", sym: "", ic: "", tr: 1, bw: 0, gl: 0, sh: 0, gw: 0, tow: 0, px: 0, mg: 0, imz: 100, tpl: "" };
// A picture as it comes: no shape, tint or brightness change.
export const PLAIN: Partial<Design> = { psh: 0, ptn: 0, pbr: 100 };

const pictures = new Map<string, Promise<HTMLCanvasElement>>();

/** loadPicture fetches a picture once and draws it on a canvas, so the
 * badge can be saved as a PNG. A picture is an address on another site
 * (it comes through BadgARR, which keeps the canvas exportable) or
 * "flag:4x3/<code>" or "flag:1x1/<code>". */
export function loadPicture(src: string): Promise<HTMLCanvasElement> {
  let p = pictures.get(src);
  if (!p) {
    const join = joinParts(src);
    p = join ? joinPictures(join) : pictureURL(src).then(fetchPicture);
    pictures.set(src, p);
    p.catch(() => pictures.delete(src));
  }
  return p;
}

async function pictureURL(src: string): Promise<string> {
  const flag = /^flag:(4x3|1x1)\/([a-z0-9-]+)$/.exec(src);
  if (flag) {
    const f = (await flags()).FLAGS.find((x) => x.code === flag[2]);
    if (!f) throw new Error("There is no such flag.");
    return flag[1] === "1x1" ? f.square : f.wide;
  }
  if (!/^https?:\/\//i.test(src)) throw new Error("This picture's address is not a web address.");
  return "/api/image?url=" + encodeURIComponent(src);
}

/** pictureFile draws a picture the person chose from their own device. */
export async function pictureFile(file: File): Promise<HTMLCanvasElement> {
  return toCanvas(new Uint8Array(await file.arrayBuffer()));
}

async function fetchPicture(url: string): Promise<HTMLCanvasElement> {
  const res = await fetch(url, { credentials: "same-origin" });
  if (!res.ok) throw new Error("This picture could not be downloaded from its site.");
  return toCanvas(new Uint8Array(await res.arrayBuffer()));
}

const MAXH = 480; // pictures are kept at most this tall: twice the badge height
const MAXW = 8192; // and at most this wide
// A small file can claim a huge picture (a "decompression bomb") that would
// take the page's memory: a picture's size is read from its header first.
const MAX_SIDE = 20000, MAX_PIXELS = 64e6;

/** headerSize reads a PNG's, GIF's, WebP's or JPEG's size without decoding it. */
function headerSize(b: Uint8Array, type: string): [number, number] | null {
  const be16 = (i: number) => (b[i] << 8) | b[i + 1], le16 = (i: number) => b[i] | (b[i + 1] << 8);
  const le24 = (i: number) => b[i] | (b[i + 1] << 8) | (b[i + 2] << 16);
  if (b.length < 30) return null;
  if (type === "image/png") return [((b[16] << 24) >>> 0) + (b[17] << 16) + be16(18), ((b[20] << 24) >>> 0) + (b[21] << 16) + be16(22)];
  if (type === "image/gif") return [le16(6), le16(8)];
  if (type === "image/webp") {
    const chunk = String.fromCharCode(...b.subarray(12, 16));
    if (chunk === "VP8X") return [1 + le24(24), 1 + le24(27)];
    if (chunk === "VP8L") return [1 + (((b[22] & 0x3f) << 8) | b[21]), 1 + (((b[24] & 0x0f) << 10) | (b[23] << 2) | ((b[22] & 0xc0) >> 6))];
    if (chunk === "VP8 ") return [le16(26) & 0x3fff, le16(28) & 0x3fff];
    return null;
  }
  if (type === "image/jpeg") {
    // The frame header (SOF0 to SOF15, not DHT, JPG or DAC) holds the size.
    for (let i = 2; i + 9 < b.length && b[i] === 0xff; ) {
      const m = b[i + 1];
      if (m >= 0xc0 && m <= 0xcf && m !== 0xc4 && m !== 0xc8 && m !== 0xcc) return [be16(i + 7), be16(i + 5)];
      i += 2 + be16(i + 2);
    }
  }
  return null;
}

async function toCanvas(b: Uint8Array): Promise<HTMLCanvasElement> {
  const head = String.fromCharCode(...b.subarray(0, 16));
  let type = "", w = 0, h = 0;
  if (b[0] === 0x89 && head.slice(1, 4) === "PNG") type = "image/png";
  else if (b[0] === 0xff && b[1] === 0xd8) type = "image/jpeg";
  else if (head.startsWith("GIF8")) type = "image/gif";
  else if (head.startsWith("RIFF") && head.slice(8, 12) === "WEBP") type = "image/webp";
  else if (head.slice(4, 12) === "ftypavif") type = "image/avif";
  else {
    const text = new TextDecoder().decode(b.subarray(0, 4096));
    const tag = /<svg\b[^>]*>/i.exec(text)?.[0];
    if (!tag) throw new Error("This is not a picture BadgARR can use (PNG, JPG, WebP, GIF, AVIF or SVG).");
    type = "image/svg+xml";
    // Attributes in double or single quotes.
    const num = (k: string) => Number.parseFloat(new RegExp(`\\s${k}=["']([\\d.]+)(px)?["']`).exec(tag)?.[1] || "");
    const vb = /viewBox=["']\s*[-\d.]+[\s,]+[-\d.]+[\s,]+([\d.]+)[\s,]+([\d.]+)/.exec(tag);
    w = num("width") || (vb ? +vb[1] : 0);
    h = num("height") || (vb ? +vb[2] : 0);
    if (!w || !h) [w, h] = [300, 150];
  }
  const size = type === "image/svg+xml" ? null : headerSize(b, type);
  if (size) {
    [w, h] = size;
    if (!w || !h || w > MAX_SIDE || h > MAX_SIDE || w * h > MAX_PIXELS) throw new Error(`This picture is too large (${w} × ${h} pixels).`);
  }
  const url = URL.createObjectURL(new Blob([b as BlobPart], { type }));
  try {
    const img = new Image();
    img.src = url;
    await img.decode();
    if (!w || !h) [w, h] = [img.naturalWidth, img.naturalHeight];
    // SVGs are drawn large enough to stay sharp; other pictures keep their size up to MAXH.
    const scale = Math.min(type === "image/svg+xml" ? MAXH / h : Math.min(1, MAXH / h), MAXW / w);
    const cv = document.createElement("canvas");
    cv.width = Math.max(1, Math.round(w * scale));
    cv.height = Math.max(1, Math.round(h * scale));
    cv.getContext("2d")!.drawImage(img, 0, 0, cv.width, cv.height);
    return cv;
  } catch (e) {
    throw new Error("This picture could not be read.", { cause: e });
  } finally {
    URL.revokeObjectURL(url);
  }
}

/** joinSource is the picture of a pack's badges side by side (DV and HLG for
 * "DV HLG"), with a gap of gap percent of their height between them. */
export const joinSource = (urls: string[], gap = 8) => `join:${Math.round(gap)}:${urls.map((u) => u.replace(/ /g, "%20")).join(" ")}`;
/** joinParts reads a join picture back: its gap and addresses. */
export const joinParts = (src: string) => {
  const m = /^join:(\d+):(.+)$/.exec(src);
  return m ? { gap: +m[1], urls: m[2].split(" ") } : null;
};

/** joinPictures loads the 2 to 4 pack badges of a join picture, which are
 * web addresses only (never another join), and puts them side by side. */
function joinPictures(j: { gap: number; urls: string[] }): Promise<HTMLCanvasElement> {
  if (j.urls.length < 2 || j.urls.length > 4 || !j.urls.every((u) => /^https?:\/\//i.test(u)) || j.gap > 100)
    return Promise.reject(new Error("A joined picture is 2 to 4 pack badges."));
  return Promise.all(j.urls.map(loadPicture)).then((cs) => joined(cs, j.gap));
}

function joined(cs: HTMLCanvasElement[], gap: number): HTMLCanvasElement {
  let h = Math.min(MAXH, Math.max(...cs.map((c) => c.height)));
  // As wide as MAXW at most: a lower picture when the badges are very wide.
  const across = cs.reduce((a, c) => a + c.width / c.height, 0) + (gap / 100) * (cs.length - 1);
  h = Math.min(h, MAXW / across);
  const g = (h * gap) / 100;
  const ws = cs.map((c) => (c.width * h) / c.height);
  const cv = document.createElement("canvas");
  cv.width = Math.max(1, Math.round(ws.reduce((a, w) => a + w, 0) + g * (cs.length - 1)));
  cv.height = Math.max(1, Math.round(h)); // never a canvas 0 pixels high
  const ctx = cv.getContext("2d")!;
  ctx.imageSmoothingQuality = "high";
  let x = 0;
  cs.forEach((c, i) => {
    ctx.drawImage(c, x, 0, ws[i], h);
    x += ws[i] + g;
  });
  return cv;
}

/** adjustPicture applies the picture settings: shape, one-colour tint and brightness. */
export function adjustPicture(base: HTMLCanvasElement, d: Pick<Design, "psh" | "ptn" | "ptc" | "pbr">): HTMLCanvasElement {
  if (!d.psh && !d.ptn && d.pbr === 100) return base;
  let w = base.width, h = base.height, sx = 0, sy = 0;
  if (d.psh === 2) {
    // A circle: the middle square of the picture.
    const s = Math.min(w, h);
    sx = (w - s) / 2;
    sy = (h - s) / 2;
    w = h = s;
  }
  const cv = document.createElement("canvas");
  cv.width = w;
  cv.height = h;
  const ctx = cv.getContext("2d", { willReadFrequently: true })!;
  if (d.psh) {
    ctx.beginPath();
    if (d.psh === 2) ctx.arc(w / 2, h / 2, w / 2, 0, Math.PI * 2);
    else ctx.roundRect(0, 0, w, h, Math.min(w, h) * 0.2);
    ctx.clip();
  }
  ctx.drawImage(base, sx, sy, w, h, 0, 0, w, h);
  if (d.ptn || d.pbr !== 100) {
    const px = ctx.getImageData(0, 0, w, h), a = px.data, k = d.pbr / 100;
    const t = /^#[0-9a-f]{6}$/i.test(d.ptc) ? [1, 3, 5].map((i) => Number.parseInt(d.ptc.slice(i, i + 2), 16)) : [255, 255, 255];
    for (let i = 0; i < a.length; i += 4) {
      if (!a[i + 3]) continue;
      for (let c = 0; c < 3; c++) a[i + c] = Math.min(255, (d.ptn ? t[c] : a[i + c]) * k);
    }
    ctx.putImageData(px, 0, 0);
  }
  return cv;
}

// ---------- drawing a whole badge

type Pic = (CanvasImageSource & { width: number; height: number }) | null;

/** paint draws the badge: with its pack template when it has one, else with its look. */
export function paint(cv: HTMLCanvasElement, d: Design, img: Pic): number {
  const t = d.tpl ? templateById(d.tpl) : undefined;
  if (!t) return draw(cv, d, img);
  const up = (x: string) => (d.cs === "u" ? x.toUpperCase() : x).trim();
  return t.draw(cv, { main: up(d.txt), sub: up(d.t2), img }, H);
}

/** ready waits for everything the design's drawing needs: fonts, icons and its template's fonts. */
export async function ready(d: Design) {
  const t = d.tpl ? templateById(d.tpl) : undefined;
  await Promise.all([fontsReady(d), iconReady(d), ...(t ? t.fonts.map((f) => document.fonts.load(f).catch(() => undefined)) : [])]);
}

/** renderDesign draws a finished badge on a new canvas; upload is a picture
 * of the person's own, used when the design has no picture address. */
export async function renderDesign(d: Design, upload?: HTMLCanvasElement | null): Promise<HTMLCanvasElement> {
  const [base] = await Promise.all([d.pic ? loadPicture(d.pic) : Promise.resolve(upload || null), ready(d)]);
  const cv = document.createElement("canvas");
  paint(cv, d, base ? adjustPicture(base, d) : null);
  return cv;
}
