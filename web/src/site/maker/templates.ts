/*
 * Pack templates: a creator's own recipe for drawing a badge, so a badge their
 * pack lacks (DV + HLG, say) can be made in the pack's look.
 *
 * Master System's renderers are ported from jayedanik/nuvio-master-badge-system
 * (scripts/build_all_bespoke_themed_badges_v5.py; MIT, as its README states).
 * Their Windows fonts are replaced by bundled open ones: Consolas Bold by
 * Roboto Mono Bold, Arial Bold by Inter Bold.
 */

/** What a template draws: the main text, a smaller second text, an optional picture (a flag or logo). */
export type TemplateText = { main: string; sub: string; img?: CanvasImageSource & { width: number; height: number } | null };

export type Template = {
  id: string;
  name: string;
  by: string; // the creator
  source: string; // where the recipe comes from
  fonts: string[]; // CSS font strings to load first
  /** pack says whether a pack (address and name) was drawn with this template. */
  pack: (url: string, name: string) => boolean;
  draw: (cv: HTMLCanvasElement, t: TemplateText, H: number) => number;
};

const MASTER = "https://github.com/jayedanik/nuvio-master-badge-system";

type Ink = { w: number; up: number; down: number; left: number };
function ink(ctx: CanvasRenderingContext2D, text: string, font: string): Ink {
  ctx.font = font;
  const m = ctx.measureText(text);
  return { w: m.actualBoundingBoxLeft + m.actualBoundingBoxRight, up: m.actualBoundingBoxAscent, down: m.actualBoundingBoxDescent, left: m.actualBoundingBoxLeft };
}
/** text draws text so its ink starts at x and is centred on cy, as the Pillow renderers do. */
function text(ctx: CanvasRenderingContext2D, s: string, font: string, x: number, cy: number, fill: string) {
  const k = ink(ctx, s, font);
  ctx.fillStyle = fill;
  ctx.textBaseline = "alphabetic";
  ctx.fillText(s, x + k.left, cy + (k.up - k.down) / 2);
}
/** fresh resets the canvas before anything is measured, so no state an
 * earlier drawing left on it (letter spacing, say) changes the widths. */
function fresh(cv: HTMLCanvasElement) {
  cv.width = 1;
  cv.height = 1;
  return cv.getContext("2d")!;
}
/** picture draws a flag or logo with slightly rounded corners. */
function picture(ctx: CanvasRenderingContext2D, img: TemplateText["img"], x: number, cy: number, h: number, r: number) {
  if (!img) return 0;
  const w = (img.width * h) / img.height;
  ctx.save();
  ctx.beginPath();
  ctx.roundRect(x, cy - h / 2, w, h, r);
  ctx.clip();
  ctx.drawImage(img, x, cy - h / 2, w, h);
  ctx.restore();
  return w;
}

// Master System renders 96 px tall; F turns its sizes into ours.
const vfd: Template = {
  id: "master-vfd",
  name: "Audiophile VFD",
  by: "Master System",
  source: MASTER,
  fonts: ['700 40px "Roboto Mono"'],
  pack: (url) => /audiophile-vfd/i.test(url),
  draw(cv, t, H) {
    const F = H / 96, ctx = fresh(cv);
    const padY = 6 * F, h = H - padY * 2, padH = 24 * F, gap = 10 * F, imgH = 28 * F;
    const fm = `700 ${34 * F}px "Roboto Mono", ui-monospace, monospace`, fs = `700 ${22 * F}px "Roboto Mono", ui-monospace, monospace`;
    const m = t.main ? ink(ctx, t.main, fm) : null, s = t.sub ? ink(ctx, t.sub, fs) : null, dot = ink(ctx, "•", fm);
    const iw = t.img ? (t.img.width * imgH) / t.img.height : 0;
    const parts = [iw, m?.w || 0, s ? dot.w : 0, s?.w || 0].filter((w) => w > 0);
    const content = parts.reduce((a, w) => a + w, 0) + gap * Math.max(0, parts.length - 1);
    const W = Math.ceil(Math.max(235 * F, padH * 2 + content));
    cv.width = W;
    cv.height = H;
    ctx.clearRect(0, 0, W, H);
    // The chassis, its smoked glass window and the window's scan lines.
    ctx.beginPath();
    ctx.roundRect(4 * F, padY, W - 8 * F, h, 6 * F);
    ctx.fillStyle = "rgb(18,20,24)";
    ctx.fill();
    ctx.lineWidth = 1.5 * F;
    ctx.strokeStyle = "rgb(50,54,62)";
    ctx.stroke();
    const wi = 4 * F;
    ctx.beginPath();
    ctx.roundRect(4 * F + wi, padY + wi, W - 8 * F - 2 * wi, h - 2 * wi, 4 * F);
    ctx.fillStyle = "rgb(6,22,28)";
    ctx.fill();
    ctx.lineWidth = 1.2 * F;
    ctx.strokeStyle = "rgb(35,60,72)";
    ctx.stroke();
    ctx.lineWidth = F;
    ctx.strokeStyle = "rgba(12,38,48,0.63)";
    for (let y = padY + wi + 2 * F; y < padY + h - wi; y += 2.5 * F) {
      ctx.beginPath();
      ctx.moveTo(4 * F + wi, y);
      ctx.lineTo(W - 4 * F - wi, y);
      ctx.stroke();
    }
    const cy = padY + h / 2, cyan = "rgb(0,240,255)";
    let x = (W - content) / 2;
    if (t.img) x += picture(ctx, t.img, x, cy, imgH, 3 * F) + gap;
    if (m) (text(ctx, t.main, fm, x, cy, cyan), (x += m.w + gap));
    if (s) {
      text(ctx, "•", fm, x, cy, cyan);
      x += dot.w + gap;
      text(ctx, t.sub, fs, x, cy, cyan);
    }
    return W;
  },
};

const pristine: Template = {
  id: "master-pristine",
  name: "Pristine",
  by: "Master System",
  source: MASTER,
  fonts: ['700 40px "Inter"'],
  pack: (url) => /nuvio-master-badge-system\/(?:refs\/heads\/)?main\/badges\.json/i.test(url),
  draw(cv, t, H) {
    const F = H / 96, ctx = fresh(cv);
    const padH = 20 * F, gap = 10 * F, imgH = 32 * F, div = 1.5 * F;
    const fm = `700 ${34 * F}px "Inter", Arial, sans-serif`, fs = `700 ${22 * F}px "Inter", Arial, sans-serif`;
    const m = t.main ? ink(ctx, t.main, fm) : null, s = t.sub ? ink(ctx, t.sub, fs) : null;
    const iw = t.img ? (t.img.width * imgH) / t.img.height : 0;
    const parts = [iw, m?.w || 0, s ? div : 0, s?.w || 0].filter((w) => w > 0);
    const content = parts.reduce((a, w) => a + w, 0) + gap * Math.max(0, parts.length - 1);
    const W = Math.ceil(Math.max(235 * F, padH * 2 + content));
    cv.width = W;
    cv.height = H;
    ctx.clearRect(0, 0, W, H);
    const cy = H / 2;
    let x = padH;
    if (t.img) x += picture(ctx, t.img, x, cy, imgH, 3 * F) + gap;
    if (m) (text(ctx, t.main, fm, x, cy, "#ffffff"), (x += m.w + gap));
    if (s) {
      ctx.beginPath();
      ctx.moveTo(x + div / 2, cy - 14 * F);
      ctx.lineTo(x + div / 2, cy + 14 * F);
      ctx.lineWidth = div;
      ctx.strokeStyle = "rgba(150,160,175,0.7)";
      ctx.stroke();
      x += div + gap;
      text(ctx, t.sub, fs, x, cy, "rgb(200,210,225)");
    }
    return W;
  },
};

export const TEMPLATES: Template[] = [vfd, pristine];

export const templateById = (id: string) => TEMPLATES.find((t) => t.id === id);
export const templateFor = (url = "", name = "") => TEMPLATES.find((t) => t.pack(url, name));

// FR Badges draws its packs with the looks of its maker (which BadgARR's maker
// is): each FR pack's look, by the pack's name.
const FR_LOOKS: Record<string, string> = {
  "fr glass": "Glass", "fr solid": "Solid", "fr light": "Light", "fr neon": "Neon text", "fr frost": "Frost", "fr minimal": "Minimal",
  "fr black & white": "Black & white", "fr white & black": "White & black", "fr text white": "Text white", "fr text black": "Text black",
};
/** packLook names the maker look that matches a pack, when there is one. */
export const packLook = (name = "") => FR_LOOKS[name.trim().toLowerCase()];
