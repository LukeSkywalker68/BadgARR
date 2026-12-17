/*
 * Badge drawing for "Make a badge", ported from the badge maker of FR Badges
 * (https://github.com/farizmohd70/FR-Badges, assets/draw.js): its looks,
 * icons and layout. BadgARR adds a gradient text colour.
 *
 * MIT License
 *
 * Copyright (c) 2026 farizmohd70
 *
 * Permission is hereby granted, free of charge, to any person obtaining a copy
 * of this software and associated documentation files (the "Software"), to deal
 * in the Software without restriction, including without limitation the rights
 * to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
 * copies of the Software, and to permit persons to whom the Software is
 * furnished to do so, subject to the following conditions:
 *
 * The above copyright notice and this permission notice shall be included in all
 * copies or substantial portions of the Software.
 *
 * THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
 * IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
 * FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
 * AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
 * LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
 * OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
 * SOFTWARE.
 */

/** Badge height in pixels. Silo gets it at the standard size when the
 * profile's Badge look asks for it. */
export const H = 240;
const MAXR = 5.7, MINR = 1.25;

export const FONTS = [
  "Inter", "Poppins", "Montserrat", "Rubik", "Space Grotesk", "Oswald", "Barlow Condensed", "Bebas Neue", "Anton", "Playfair Display", "Roboto Mono",
  // Badge Kit's fonts, and Weebzone's.
  "Geist", "Archivo", "Noto Sans", "Archivo Black", "Orbitron", "Press Start 2P", "Rubik Mono One",
];

export type Grad = "none" | "h" | "v" | "d";

/** Design holds every setting of a made badge. A picture from a pack, a
 * logo or a flag is kept as its address (pic); your own image is not kept
 * (it would not fit in a profile twice). */
export type Design = {
  txt: string; t2: string; s2: number; sym: string; font: string; wt: number; sz: number; ls: number; cs: "n" | "u";
  fg: string; fg2: string; tgd: Grad; // text colour, and BadgARR's text gradient
  tow: number; toc: string; sh: number; shs: number; gw: number; gc: string;
  ic: string; imz: number;
  pic: string; pnm: string; psh: number; ptn: number; ptc: string; pbr: number; // picture: address, name, shape, tint, tint colour, brightness
  tpl: string; // a pack template (templates.ts) that draws the badge instead of the look
  tr: number; bg1: string; bg2: string; gd: Grad; bgo: number; gl: number;
  bc: string; bw: number; bgr: number; bc2: string;
  rd: number; px: number; mg: number;
};

/** The look settings a preset sets; text, font, icon and spacing stay. */
const LOOK: Partial<Design> = {
  tpl: "", shs: 35, gw: 0, gc: "#ffffff", bgr: 0, bc2: "#ffffff", bg1: "#1f3a8a", bg2: "#1f3a8a", gd: "none", fg: "#ffffff", fg2: "#ffffff", tgd: "none",
  bc: "#ffffff", bw: 0, rd: 90, sh: 0, tr: 0, bgo: 100, gl: 0, tow: 0, toc: "#000000",
};

export const DEFAULT = {
  ...LOOK,
  txt: "4K", t2: "", s2: 70, sym: "", font: "Inter", wt: 700, sz: 120, ls: 0, cs: "u",
  ic: "", imz: 56, px: 72, mg: 0,
  pic: "", pnm: "", psh: 0, ptn: 0, ptc: "#ffffff", pbr: 100, tpl: "",
} as Design;

export type Preset = Partial<Design> & { n: string };

export const PRESETS: Preset[] = [
  { n: "Glass", bg1: "#3d4f86", bg2: "#151a34", gd: "v", bc: "#ffffff", bw: 3, gl: 1, sh: 1 },
  { n: "Solid", bg1: "#2563eb", sh: 1 },
  { n: "Light", bg1: "#ffffff", bg2: "#e6e9f0", gd: "v", fg: "#13161b", bc: "#c8ceda", bw: 4 },
  { n: "Neon", bg1: "#0a0c10", fg: "#39ff88", bc: "#39ff88", bw: 8 },
  { n: "Frost", bg1: "#ffffff", bgo: 22, bc: "#ffffff", bw: 3, sh: 1 },
  { n: "Minimal", bg1: "#14161b", fg: "#e6e9f0", bc: "#2b2f38", bw: 4 },
  { n: "Black & white", bg1: "#000000", bc: "#ffffff", bw: 6, rd: 24 },
  { n: "White & black", bg1: "#ffffff", fg: "#000000", bc: "#000000", bw: 6, rd: 24 },
  { n: "Text white", tr: 1, sh: 1 },
  { n: "Text black", tr: 1, fg: "#000000" },
  { n: "Neon text", tr: 1, fg: "#ffffff", fg2: "#39ff88", tgd: "d" },
  { n: "Deep blue", bg1: "#1f3a8a", bg2: "#0b1d52", gd: "v", sh: 1 },
  { n: "Neon pink", bg1: "#12081a", fg: "#ff4fd8", bc: "#ff4fd8", bw: 8 },
  { n: "Outline", tr: 1, bc: "#ffffff", bw: 8 },
  { n: "Comic text", tr: 1, tow: 7, toc: "#000000", sh: 0 },
  { n: "Sunset", bg1: "#ff512f", bg2: "#dd2476", gd: "h", rd: 90, sh: 1 },
  { n: "Ocean", bg1: "#00c6ff", bg2: "#0072ff", gd: "h", sh: 1 },
  { n: "Forest", bg1: "#11998e", bg2: "#38ef7d", gd: "h", fg: "#06231a" },
  { n: "Purple", bg1: "#7f00ff", bg2: "#e100ff", gd: "h", gl: 1, sh: 1 },
  { n: "Red alert", bg1: "#ff1f1f", bg2: "#7a0000", gd: "v", gl: 1, sh: 1 },
  { n: "Gold", bg1: "#f7d36b", bg2: "#c58f1d", gd: "v", fg: "#2b1a00", bc: "#fff2b8", bw: 6, rd: 70 },
  { n: "Sticker", bg1: "#ffe14d", fg: "#111111", bc: "#111111", bw: 8 },
  { n: "Neon glow", bg1: "#05070d", fg: "#7df9ff", bc: "#7df9ff", bw: 4, gw: 26, gc: "#00e5ff" },
  { n: "Rainbow edge", bg1: "#111318", bc: "#ff4fd8", bc2: "#4fd8ff", bgr: 1, bw: 8 },
  { n: "Chrome", bg1: "#f4f6fa", bg2: "#9aa3b2", gd: "v", fg: "#1b1f27", bc: "#ffffff", bc2: "#6b7383", bgr: 1, bw: 5, gl: 1 },
  { n: "Glow text", tr: 1, gw: 30, gc: "#ffffff" },
];

/** withPreset applies a look and keeps the text, font, icon and spacing. */
export function withPreset(d: Design, p: Preset): Design {
  const { n: _n, ...look } = p;
  return { ...d, ...LOOK, px: d.px, ...look } as Design;
}

// Built-in icons on a 24 x 24 grid.
const STROKE: Record<string, boolean> = { check: true };
const ICON_PATHS: Record<string, string> = (() => {
  const star: string[] = [];
  for (let i = 0; i < 10; i++) {
    const r = i % 2 ? 4.7 : 11.3, t = ((-90 + 36 * i) * Math.PI) / 180;
    star.push((i ? "L" : "M") + (12 + r * Math.cos(t)).toFixed(2) + " " + (12.6 + r * Math.sin(t)).toFixed(2));
  }
  return {
    star: star.join("") + "Z",
    sparkle: "M12 1C13 8 16 11 23 12C16 13 13 16 12 23C11 16 8 13 1 12C8 11 11 8 12 1Z",
    heart: "M12 21.35l-1.45-1.32C5.4 15.36 2 12.28 2 8.5 2 5.42 4.42 3 7.5 3c1.74 0 3.41.81 4.5 2.09C13.09 3.81 14.76 3 16.5 3 19.58 3 22 5.42 22 8.5c0 3.78-3.4 6.86-8.55 11.54L12 21.35z",
    play: "M7 4.5v15l13-7.5z",
    bolt: "M13 2L4 14h6l-1 8 9-12h-6z",
    check: "M4 12.5l5 5L20 6.5",
    diamond: "M12 2l9 8-9 12L3 10z",
    shield: "M12 2l8 3v6c0 5-3.5 9.5-8 11-4.5-1.5-8-6-8-11V5z",
    sound: "M3 9v6h4l5 5V4L7 9H3zm13.5 3c0-1.77-1.02-3.29-2.5-4.03v8.05c1.48-.73 2.5-2.25 2.5-4.02zM14 3.23v2.06c2.89.86 5 3.54 5 6.71s-2.11 5.85-5 6.71v2.06c4.01-.91 7-4.49 7-8.77s-2.99-7.86-7-8.77z",
    screen: "M21 3H3c-1.1 0-2 .9-2 2v12c0 1.1.9 2 2 2h5v2h8v-2h5c1.1 0 2-.9 2-2V5c0-1.1-.9-2-2-2zm0 14H3V5h18v12z",
    film: "M18 4l2 4h-3l-2-4h-2l2 4h-3l-2-4H8l2 4H7L5 4H4c-1.1 0-2 .9-2 2v12c0 1.1.9 2 2 2h16c1.1 0 2-.9 2-2V4h-4z",
    crown: "M5 16L3 5l5.5 5L12 4l3.5 6L21 5l-2 11H5zm14 3c0 .6-.4 1-1 1H6c-.6 0-1-.4-1-1v-1h14v1z",
    flame: "M13.5.67s.74 2.65.74 4.8c0 2.06-1.35 3.73-3.41 3.73-2.07 0-3.63-1.67-3.63-3.73l.03-.36C5.21 7.51 4 10.62 4 14c0 4.42 3.58 8 8 8s8-3.58 8-8C20 8.61 17.41 3.8 13.5.67zM11.71 19c-1.78 0-3.22-1.4-3.22-3.14 0-1.62 1.05-2.76 2.81-3.12 1.77-.36 3.6-1.21 4.62-2.58.39 1.29.59 2.65.59 4.04 0 2.65-2.15 4.8-4.8 4.8z",
  };
})();
export const ICONS: [string, string][] = [
  ["star", "Star"], ["sparkle", "Sparkle"], ["heart", "Heart"], ["play", "Play"], ["bolt", "Lightning"], ["check", "Tick"], ["diamond", "Diamond"],
  ["shield", "Shield"], ["sound", "Sound"], ["screen", "Screen"], ["film", "Film"], ["crown", "Crown"], ["flame", "Flame"],
];
// Phosphor icons ("ph:<weight>/<name>", on a 256 x 256 grid), added as their set loads.
const MORE: Record<string, string> = {};
export const addIconPath = (k: string, d: string) => void (MORE[k] = d);
const ICO: Record<string, Path2D> = {};
const icon = (k: string) => ICO[k] || (ICON_PATHS[k] || MORE[k] ? (ICO[k] = new Path2D(ICON_PATHS[k] || MORE[k])) : null);
const grid = (k: string) => (k.startsWith("ph:") ? 256 : 24);
/** builtInIcon gives a built-in icon's path, to show it in the maker. */
export const builtInIcon = (k: string) => ({ d: ICON_PATHS[k], stroke: !!STROKE[k] });

type Part = { k: "img" | "ic" | "sym"; w: number; h?: number; fs?: number };

/** draw paints the badge on the canvas (resizing it) and answers its width. */
export function draw(cv: HTMLCanvasElement, o: Design, img?: CanvasImageSource & { width: number; height: number } | null): number {
  const ctx = cv.getContext("2d")!;
  const fam = `"${o.font}", system-ui, sans-serif`;
  const up = (s: string) => (o.cs === "u" ? s.toUpperCase() : s);
  const two = !!(o.t2 && o.t2.trim()), t1 = up(o.txt || ""), t2 = two ? up(o.t2.trim()) : "", hasT = !!(t1.trim() || two);
  const padX = +o.px;
  const ls = () => { try { (ctx as any).letterSpacing = o.ls + "px"; } catch { /* older browsers */ } };
  const fnt = (s: number) => `${o.wt} ${s}px ${fam}`;
  const cap = (s: number) => { ctx.font = fnt(s); ls(); return ctx.measureText("H").actualBoundingBoxAscent || s * 0.7; };
  const tww = (t: string, s: number) => { ctx.font = fnt(s); ls(); return ctx.measureText(t).width - (o.ls || 0); };
  // picMost, when given, is the widest the picture may be.
  const lay = (sz: number, picMost = Infinity) => {
    const s1 = two ? sz * 0.62 : sz, s2 = two ? (s1 * o.s2) / 100 : 0, w1 = hasT ? tww(t1, s1) : 0, w2 = two ? tww(t2, s2) : 0, tw = Math.max(w1, w2);
    const c1 = cap(s1), c2 = two ? cap(s2) : 0, gap = two ? s1 * 0.26 : 0, bh = two ? c1 + gap + c2 : c1, LH = two ? (s1 + s2) * 0.8 : sz * 0.95;
    const L: Part[] = [];
    if (img) {
      // The picture keeps its shape: a wide one is made lower rather than narrower.
      let h = (H * o.imz) / 100, w = (h * img.width) / img.height;
      const most = Math.min(Math.max(H, H * MAXR - 2 * (padX + mg)), picMost);
      if (w > most) [w, h] = [most, (most * img.height) / img.width];
      L.push({ k: "img", w, h });
    }
    if (o.ic && icon(o.ic)) L.push({ k: "ic", w: LH, h: LH });
    if (o.sym) { const fs = two ? LH : sz; ctx.font = `400 ${fs}px ${fam}`; try { (ctx as any).letterSpacing = "0px"; } catch { /* */ } L.push({ k: "sym", w: ctx.measureText(o.sym).width, fs }); }
    const gp = sz * 0.22, lw = L.length ? L.reduce((a, l) => a + l.w, 0) + gp * (L.length - (hasT ? 0 : 1)) : 0;
    return { s1, s2, w1, w2, tw, c1, c2, gap, bh, L, gp, lw, w: Math.ceil(padX * 2 + tw + lw) };
  };
  const mg = Math.max(0, Math.min(100, +o.mg || 0));
  let size = o.sz, m = lay(size);
  for (let i = 0; i < 5; i++) {
    let f = 1;
    if (two && m.bh > H * 0.78) f = Math.min(f, (H * 0.78) / m.bh);
    if (m.w > H * MAXR - 2 * mg) f = Math.min(f, ((H * MAXR - 2 * mg - padX * 2) / (m.w - padX * 2)) * 0.99);
    if (f >= 1) break;
    size = Math.floor(size * f);
    m = lay(size);
  }
  // A very wide picture beside text can leave the text no room, however small
  // it gets: rather than cut the badge off, the picture gives way, keeping its
  // shape. A badge that already fits is not changed.
  const room = Math.floor(H * MAXR) - 2 * mg;
  if (img && m.w > room) {
    const pic = m.L.find((l) => l.k === "img");
    const picMost = pic ? room - (m.w - pic.w) - 1 : 0;
    if (picMost > 0) m = lay(size, picMost);
  }
  const W = Math.min(Math.max(m.w, Math.round(H * MINR)), Math.floor(H * MAXR) - 2 * mg);
  const Wf = W + 2 * mg;
  cv.width = Wf;
  cv.height = H;
  ctx.clearRect(0, 0, Wf, H);
  if (mg) ctx.setTransform(1, 0, 0, 1, mg, 0);
  const bw = +o.bw, r = Math.min(+o.rd, H / 2, W / 2), ins = bw / 2;
  const grad = (g: Grad, a: string, b: string, x0: number, y0: number, x1: number, y1: number): string | CanvasGradient => {
    if (g === "none") return a;
    const lg = g === "h" ? ctx.createLinearGradient(x0, 0, x1, 0) : g === "v" ? ctx.createLinearGradient(0, y0, 0, y1) : ctx.createLinearGradient(x0, y0, x1, y1);
    lg.addColorStop(0, a);
    lg.addColorStop(1, b);
    return lg;
  };
  ctx.beginPath();
  ctx.roundRect(ins, ins, W - bw, H - bw, Math.max(0, r - ins));
  if (!o.tr) { ctx.save(); ctx.globalAlpha = o.bgo / 100; ctx.fillStyle = grad(o.gd, o.bg1, o.bg2, 0, 0, W, H); ctx.fill(); ctx.restore(); }
  if (o.gl && !o.tr) {
    ctx.save();
    ctx.beginPath();
    ctx.roundRect(ins, ins, W - bw, H - bw, Math.max(0, r - ins));
    ctx.clip();
    const g2 = ctx.createLinearGradient(0, 0, 0, H * 0.6);
    g2.addColorStop(0, "rgba(255,255,255,.34)");
    g2.addColorStop(1, "rgba(255,255,255,0)");
    ctx.fillStyle = g2;
    ctx.fillRect(0, 0, W, H * 0.6);
    ctx.restore();
  }
  if (bw > 0) {
    ctx.beginPath();
    ctx.roundRect(ins, ins, W - bw, H - bw, Math.max(0, r - ins));
    ctx.lineWidth = bw;
    ctx.strokeStyle = o.bgr ? grad("d", o.bc, o.bc2, 0, 0, W, H) : o.bc;
    ctx.stroke();
  }
  const x0 = (W - (m.tw + m.lw)) / 2, cy = H / 2, tx = x0 + m.lw;
  // The text colour, or its gradient across the whole text and icons.
  const ink = () => grad(o.tgd || "none", o.fg, o.fg2 || o.fg, x0, cy - Math.max(m.bh, ...m.L.map((l) => l.h || 0)) / 2, x0 + m.tw + m.lw, cy + Math.max(m.bh, ...m.L.map((l) => l.h || 0)) / 2);
  const outl = (fn: () => void) => {
    if (o.tow > 0) { ctx.save(); ctx.lineJoin = "round"; ctx.lineWidth = o.tow * 2; ctx.strokeStyle = o.toc; fn(); ctx.restore(); }
  };
  const paint = () => {
    let x = x0;
    ctx.fillStyle = ink();
    for (const l of m.L) {
      if (l.k === "img" && img) ctx.drawImage(img, x, cy - l.h! / 2, l.w, l.h!);
      else if (l.k === "ic") {
        const P = icon(o.ic)!, g = grid(o.ic);
        ctx.save();
        ctx.translate(x, cy - l.h! / 2);
        ctx.scale(l.w / g, l.h! / g);
        if (STROKE[o.ic]) { ctx.lineWidth = 3.4; ctx.lineCap = "round"; ctx.lineJoin = "round"; ctx.strokeStyle = o.fg; ctx.stroke(P); }
        else {
          if (o.tow > 0) { ctx.lineJoin = "round"; ctx.lineWidth = (o.tow * 2 * g) / l.w; ctx.strokeStyle = o.toc; ctx.stroke(P); }
          ctx.fillStyle = o.fg;
          ctx.fill(P);
        }
        ctx.restore();
        ctx.fillStyle = ink();
      } else if (l.k === "sym") {
        ctx.font = `400 ${l.fs}px ${fam}`;
        try { (ctx as any).letterSpacing = "0px"; } catch { /* */ }
        const y = cy + l.fs! * 0.36;
        outl(() => ctx.strokeText(o.sym, x, y));
        ctx.fillText(o.sym, x, y);
      }
      x += l.w + m.gp;
    }
    if (!hasT) return;
    ctx.textBaseline = "alphabetic";
    const line = (t: string, s: number, xx: number, yy: number) => { ctx.font = fnt(s); ls(); outl(() => ctx.strokeText(t, xx, yy)); ctx.fillText(t, xx, yy); };
    if (two) {
      const top = cy - m.bh / 2, y1 = top + m.c1;
      line(t1, m.s1, tx + (m.tw - m.w1) / 2, y1);
      line(t2, m.s2, tx + (m.tw - m.w2) / 2, y1 + m.gap + m.c2);
    } else line(t1, m.s1, tx, cy + m.c1 / 2);
  };
  if (o.gw > 0) { ctx.save(); ctx.shadowColor = o.gc; ctx.shadowBlur = o.gw; paint(); paint(); ctx.restore(); }
  if (o.sh) { ctx.shadowColor = `rgba(0,0,0,${o.shs / 100})`; ctx.shadowBlur = H * 0.04 * (o.shs / 35); ctx.shadowOffsetY = H * 0.02; }
  paint();
  ctx.shadowColor = "transparent";
  ctx.shadowBlur = 0;
  ctx.shadowOffsetY = 0;
  ctx.setTransform(1, 0, 0, 1, 0, 0);
  return Wf;
}

/** fontsReady waits for the design's font, so the first drawing is right. */
export async function fontsReady(o: Design) {
  try {
    // Both lines' text: a font split by script (Noto Sans) loads each script's face for the text that needs it.
    await Promise.all([document.fonts.load(`${o.wt} 40px "${o.font}"`, (o.txt || "") + (o.t2 || "") || "A"), document.fonts.load(`400 40px "${o.font}"`, o.sym || "A")]);
  } catch {
    /* the fallback font is used */
  }
}

/** readDesign takes a saved design, filling settings it lacks. */
export function readDesign(v: unknown): Design | null {
  if (!v || typeof v !== "object") return null;
  const d = { ...DEFAULT } as Record<string, unknown>;
  for (const [k, val] of Object.entries(v as Record<string, unknown>)) {
    if (k in DEFAULT && typeof val === typeof (DEFAULT as Record<string, unknown>)[k]) d[k] = val;
  }
  if (!FONTS.includes(d.font as string)) d.font = "Inter";
  return d as Design;
}
