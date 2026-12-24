import { useEffect, useState } from "react";
import "./poster.css";

/** coverFor picks two colours from a title, so a poster without a picture
 * still gets its own cover rather than a blank card. */
function coverFor(title: string) {
  let h = 0;
  for (const ch of title) h = (h * 31 + ch.charCodeAt(0)) >>> 0;
  const a = h % 360, b = (a + 40 + (h >> 9) % 80) % 360;
  return `radial-gradient(90% 60% at 70% 20%, hsla(${b}, 70%, 55%, .55), transparent 65%), linear-gradient(165deg, hsl(${a}, 45%, 26%), hsl(${b}, 50%, 12%))`;
}

/** One badge on the preview poster. */
export type PosterBadge = {
  key: string;
  image?: string; // badge image; without one Silo draws a text badge
  text?: string; // text badge, or the label of an image badge
  position?: string; // top-left, bottom-left, bottom-right, left-edge, right-edge
  score?: string; // rating badges show a score beside their logo
  rating?: boolean; // a rating logo: Silo shows it at full size, as the size setting shrinks only badge artwork
  chip?: string; // the score's colour, for a rating drawn on a dark chip as on Silo's posters
};

const METRICS: Record<string, [number, number]> = {
  minimal: [9, 0], classic: [10, 2], vibrant: [10, 2], pill: [10, 4], square: [9, 2], plate: [12, 4], band: [12.5, 1],
};
export const MIN_STYLE_SIZE = 0.75;

/** sizeFor splits a size level as the plug-in does: Silo's own size from
 * 75% up, and below that smaller artwork in the badge images. */
export function sizeFor(level: number): { style: number; image: number } {
  return { style: Math.max(MIN_STYLE_SIZE, level), image: Math.min(1, level / MIN_STYLE_SIZE) };
}

const SPOTS = ["top-left", "left-edge", "bottom-left", "right-edge", "bottom-right"];


/** Poster draws a 2:3 poster card with badges where Silo puts them, at the
 * size Silo would draw them (its 185-unit reference card, scaled). */
export function Poster({
  badges, level = 1, preset = "classic", width = 210, title = "Preview", light = false, image, limits = true,
}: { badges: PosterBadge[]; level?: number; preset?: string; width?: number; title?: string; light?: boolean; image?: string; limits?: boolean }) {
  const [font, pad] = METRICS[preset] || METRICS.classic;
  // A picture that fails to load gets the drawn cover too.
  const [broken, setBroken] = useState("");
  useEffect(() => setBroken(""), [image]);
  const pic = image && broken !== image ? image : undefined;
  const { style, image: artScale } = sizeFor(level || 1);
  const unit = width / 185;
  const boxH = (font + 2 * pad) * 1.6 * style * unit;
  const fontPx = font * style * unit;
  const by: Record<string, PosterBadge[]> = {};
  for (const b of badges) {
    // Silo draws a stored top-right badge on the right rail.
    const spot = b.position === "top-right" ? "right-edge" : b.position && SPOTS.includes(b.position) ? b.position : "top-left";
    const list = (by[spot] ||= []);
    // A corner shows at most three badges and a rail four; Silo drops the rest.
    if (!limits || list.length < (spot.endsWith("-edge") ? 4 : 3)) list.push(b);
  }
  const group = (spot: string) =>
    by[spot] ? (
      <div className={"pc-group pc-" + spot} style={{ gap: Math.max(2, 3 * unit) }}>
        {by[spot].map((b) => (
          <span key={b.key} className={"pc-badge" + (b.chip ? " pc-chip" : "")} style={{ height: boxH * (b.chip ? 0.92 : 1), padding: b.chip ? `0 ${boxH * 0.28}px` : undefined }}>
            {b.image ? (
              <img src={b.image} alt={b.text || b.key} title={b.text || b.key} style={{ height: boxH * (b.chip ? 0.54 : b.rating ? 1 : artScale), maxWidth: width * 0.6 }} />
            ) : (
              <span className="pc-text" style={{ fontSize: fontPx, padding: `0 ${fontPx * 0.45}px`, height: boxH * 0.86 }}>{b.text || b.key}</span>
            )}
            {b.score && <span className="pc-score" style={{ fontSize: b.chip ? boxH * 0.58 : fontPx * 1.05, color: b.chip }}>{b.score}</span>}
          </span>
        ))}
      </div>
    ) : null;
  // Each side is one column, so a tall top-left stack pushes the edge
  // badges down instead of covering them.
  return (
    <div className={"poster-card" + (light ? " light" : "") + (pic ? " real" : "")} style={{ width, height: width * 1.5 }} aria-label={title}>
      {pic ? <img className="pc-bg" src={pic} alt="" referrerPolicy="no-referrer" onError={() => setBroken(pic)} />
        : !light && <div className="pc-cover" style={{ background: coverFor(title) }}><span style={{ fontSize: Math.max(13, width / 9) }}>{title}</span></div>}
      <div className="pc-col pc-left" style={{ gap: 4 * unit }}>
        {group("top-left")}
        <div className="pc-mid">{group("left-edge")}</div>
        {group("bottom-left")}
      </div>
      <div className="pc-col pc-right" style={{ gap: 4 * unit }}>
        <div className="pc-mid">{group("right-edge")}</div>
        {group("bottom-right")}
      </div>
      {!pic && light && <div className="pc-title">{title}</div>}
    </div>
  );
}
