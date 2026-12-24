import type { CSSProperties } from "react";

// How Silo draws the poster badges it makes itself: the ratings with their
// scores, and a value without an image. An admin picks a preset in Silo and
// may change its shape, colours and border; BadgARR never changes them. The
// sizes are in Silo's own unit, a 185th of the poster's width.

/** What the plug-in reports of Silo's poster badge settings (badgekit.PosterStyle). */
export type SiloStyle = {
  preset: string; shape?: string; background?: string; textColor?: string; borderColor?: string; borderWidth?: number;
  fontWeight?: string; uppercase?: boolean; shadow?: boolean; accents?: Record<string, string>;
};

type Preset = {
  font: number; padX: number; padY: number; icon: number; gap: number; weight: number; spacing: number;
  radius: number; border?: number; borderColor?: string; image?: number;
  fill?: string; tint?: number; // the badge's colour mixed into the fill, in percent
  paint: "text" | "fill" | "border"; // where the badge's colour goes
  ink?: "accent" | "readable"; // the text: in the badge's colour, or black or white on it; else white
  bar?: number; // a line in the badge's colour on its left
  textShadow?: boolean; shadow?: string;
  inset?: boolean; // on a side of the poster: away from the edge, not a tab on it
  mark?: boolean; // a source without a logo is a small coloured label
};
const ROUND = 99;

const PRESETS: Record<string, Preset> = {
  minimal: { font: 9, padX: 4, padY: 0, icon: 10, gap: 4, weight: 600, spacing: 0.1, radius: 8, paint: "text", ink: "accent", textShadow: true, inset: true },
  classic: { font: 10, padX: 8, padY: 2, icon: 11, gap: 4, weight: 600, spacing: 0.025, radius: ROUND, border: 1, fill: "rgba(0,0,0,.6)", tint: 28, paint: "fill" },
  vibrant: { font: 10, padX: 8, padY: 2, icon: 12, gap: 4, weight: 700, spacing: 0.025, radius: 10, fill: "rgba(220,220,220,.95)", tint: 100, paint: "fill", ink: "readable", shadow: "0 1px 2px rgba(0,0,0,.25)" },
  pill: { font: 10, padX: 10, padY: 4, icon: 12, gap: 4, weight: 600, spacing: 0.025, radius: ROUND, border: 1, fill: "rgba(20,20,30,.7)", tint: 20, paint: "fill" },
  square: { font: 9, padX: 6, padY: 2, icon: 10, gap: 4, weight: 700, spacing: 0.1, radius: 8, fill: "rgba(0,0,0,.8)", paint: "border", ink: "accent", bar: 2 },
  plate: { font: 12, padX: 7, padY: 4, icon: 13, gap: 5, weight: 800, spacing: 0.025, radius: 6, border: 1, borderColor: "rgba(255,255,255,.1)", fill: "rgba(0,0,0,.72)", paint: "border", shadow: "0 2px 6px rgba(0,0,0,.35)", mark: true },
  band: { font: 12.5, padX: 0, padY: 1, icon: 13, gap: 3, weight: 800, spacing: 0.025, radius: 0, paint: "text", ink: "accent", textShadow: true, inset: true },
};
/** Before a plug-in says how its Silo draws them: coloured scores on a dark pill. */
const UNKNOWN: Preset = { font: 10, padX: 6, padY: 3, icon: 10, gap: 4, weight: 800, spacing: 0.02, radius: ROUND, border: 0.5, borderColor: "rgba(255,255,255,.2)", fill: "rgba(16,17,24,.82)", paint: "text", inset: true, image: 22.4 };

const WEIGHTS: Record<string, number> = { regular: 400, semibold: 600, extrabold: 800 };
const RADIUS: Record<string, number> = { pill: ROUND, rounded: 6, square: 2 };
const LIFT = "0 1px 2px rgba(0,0,0,.85)"; // under text that sits on the artwork itself

/** The colours Silo gives its rating badges. */
const ACCENTS: Record<string, string> = { rating_imdb: "#f5c518", rating_tmdb: "#01b4e4", rating_rt: "#fa320a", rating_rt_audience: "#fa6400" };

/** What Silo writes before a score that has no logo. */
export const MARKS: Record<string, string> = { rating_imdb: "IMDb", rating_tmdb: "TMDB", rating_rt: "RT", rating_rt_audience: "RT Audience" };

const channels = (hex: string) => [1, 3, 5].map((i) => Number.parseInt(hex.slice(i, i + 2), 16) / 255);
function brightness(hex: string) {
  const [r, g, b] = channels(hex).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}
/** contrast is the WCAG ratio of two colours, 1 to 21. */
function contrast(a: string, b: string) {
  const [x, y] = [brightness(a), brightness(b)].sort((m, n) => n - m);
  return (x + 0.05) / (y + 0.05);
}
/** inkOn is black or white, whichever reads better on a colour. */
const inkOn = (hex: string) => (contrast(hex, "#000000") > contrast(hex, "#ffffff") ? "#000000" : "#ffffff");
const alpha = (hex: string) => (hex.length === 9 ? Number.parseInt(hex.slice(7), 16) / 255 : 1);

function presetOf(s?: SiloStyle): Preset {
  if (!s) return UNKNOWN;
  const p = { ...(PRESETS[s.preset] || PRESETS.classic) };
  // Bare text that gets a fill or a border keeps some room to it.
  if ((s.background && alpha(s.background) > 0) || (s.borderWidth || 0) > 0) {
    p.padX = Math.max(p.padX, p.font * 0.6);
    p.padY = Math.max(p.padY, p.font * 0.2);
  }
  return p;
}

/** imageHeight is how tall Silo draws a badge image, before its size setting. */
export function imageHeight(s?: SiloStyle) {
  const p = presetOf(s);
  return p.image ?? (p.font + 2 * p.padY) * 1.6;
}

/** onEdge says whether badges on a side of the poster are tabs on its edge. */
export const onEdge = (s?: SiloStyle) => !presetOf(s).inset;

/** plateFor is how Silo draws one of its own badges: the plate as CSS, its
 * logo's height, and how to show a source without a logo. unit is the pixels
 * of one of Silo's units; tab is the side of the poster it sits on. */
export function plateFor(id: string, s: SiloStyle | undefined, unit: number, tab?: "left" | "right"): { css: CSSProperties; icon: number; mark?: CSSProperties } {
  const p = presetOf(s);
  const accent = s?.accents?.[id] || ACCENTS[id];
  const px = (n: number) => +(n * unit).toFixed(2);
  const solid = s?.background && alpha(s.background) >= 0.5 ? s.background : undefined;
  // The badge's colour stays the text's while it reads on the fill; else it tints the fill.
  const colored = !!accent && p.paint === "text" && (!solid || contrast(accent, solid) >= 3);
  const filled = !!accent && (p.paint === "fill" || (p.paint === "text" && !colored));
  const css: CSSProperties = {
    fontSize: px(p.font), padding: `${px(p.padY)}px ${px(p.padX)}px`, gap: px(p.gap), letterSpacing: p.spacing + "em",
    fontWeight: (s?.fontWeight && WEIGHTS[s.fontWeight]) || p.weight, textTransform: s?.uppercase === false ? "none" : "uppercase",
  };

  if (s?.background) css.background = filled ? `color-mix(in srgb, ${accent} 30%, ${s.background})` : s.background;
  else if (p.fill) css.background = filled ? `color-mix(in srgb, ${accent} ${p.tint}%, ${p.fill})` : p.fill;

  const own = p.ink === "accent" && accent ? accent : p.ink === "readable" ? (accent ? inkOn(accent) : "#000000") : "#ffffff";
  css.color = colored ? accent : s?.textColor || (solid ? inkOn(solid) : s?.background && p.paint === "fill" ? "#ffffff" : own);

  const radius = px(s?.shape ? RADIUS[s.shape] : p.radius);
  const [l, r] = [tab === "left" ? 0 : radius, tab === "right" ? 0 : radius];
  css.borderRadius = `${l}px ${r}px ${r}px ${l}px`;

  const width = s?.borderWidth ?? p.border;
  if (width) {
    const line = accent && p.paint === "border" ? `color-mix(in srgb, ${accent} 45%, transparent)` : s?.borderColor || p.borderColor || "rgba(255,255,255,.15)";
    css.border = `${Math.max(0.5, px(width))}px solid ${line}`;
    if (tab === "left") css.borderLeft = 0;
    if (tab === "right") css.borderRight = 0;
  }
  if (p.bar && accent && tab !== "left") css.borderLeft = `${px(p.bar)}px solid ${accent}`;

  if (!solid && (p.textShadow || (s?.background && s.shadow !== false))) css.textShadow = LIFT;
  if (s?.shadow ?? !!p.shadow) css.boxShadow = p.shadow || "0 2px 6px rgba(0,0,0,.35)";
  return { css, icon: px(p.icon), mark: p.mark && accent ? { background: accent, color: inkOn(accent) } : undefined };
}

/** posterScore writes a score as Silo's posters do: IMDb and TMDB out of 10, Rotten Tomatoes in percent. */
export function posterScore(id: string, v: number) {
  if (id === "rating_imdb" || id === "rating_tmdb") return (v > 10 ? v / 10 : v).toFixed(1);
  return `${Math.round(v)}%`;
}
