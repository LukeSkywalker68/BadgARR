import "./poster.css";

/** One badge on the preview poster. */
export type PosterBadge = {
  key: string;
  image?: string; // badge image; without one Silo draws a text badge
  text?: string; // text badge, or the label of an image badge
  position?: string; // top-left, bottom-left, bottom-right, left-edge, right-edge
  score?: string; // rating badges show a score beside their logo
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
  badges, level = 1, preset = "classic", width = 210, title = "Preview", light = false,
}: { badges: PosterBadge[]; level?: number; preset?: string; width?: number; title?: string; light?: boolean }) {
  const [font, pad] = METRICS[preset] || METRICS.classic;
  const { style, image } = sizeFor(level || 1);
  const unit = width / 185;
  const boxH = (font + 2 * pad) * 1.6 * style * unit;
  const fontPx = font * style * unit;
  const by: Record<string, PosterBadge[]> = {};
  for (const b of badges) (by[b.position && SPOTS.includes(b.position) ? b.position : "top-left"] ||= []).push(b);
  const group = (spot: string) =>
    by[spot] ? (
      <div className={"pc-group pc-" + spot} style={{ gap: Math.max(2, 3 * unit) }}>
        {by[spot].map((b) => (
          <span key={b.key} className="pc-badge" style={{ height: boxH }}>
            {b.image ? (
              <img src={b.image} alt={b.text || b.key} title={b.text || b.key} style={{ height: boxH * image, maxWidth: width * 0.6 }} />
            ) : (
              <span className="pc-text" style={{ fontSize: fontPx, padding: `0 ${fontPx * 0.45}px`, height: boxH * 0.86 }}>{b.text || b.key}</span>
            )}
            {b.score && <span className="pc-score" style={{ fontSize: fontPx * 1.05 }}>{b.score}</span>}
          </span>
        ))}
      </div>
    ) : null;
  // Each side is one column, so a tall top-left stack pushes the edge
  // badges down instead of covering them.
  return (
    <div className={"poster-card" + (light ? " light" : "")} style={{ width, height: width * 1.5 }} aria-label={title}>
      <div className="pc-col pc-left" style={{ gap: 4 * unit }}>
        {group("top-left")}
        <div className="pc-mid">{group("left-edge")}</div>
        {group("bottom-left")}
      </div>
      <div className="pc-col pc-right" style={{ gap: 4 * unit }}>
        <div className="pc-mid">{group("right-edge")}</div>
        {group("bottom-right")}
      </div>
      <div className="pc-title">{title}</div>
    </div>
  );
}
