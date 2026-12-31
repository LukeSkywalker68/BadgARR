import { useEffect, useState } from "react";
import { imageHeight, MARKS, onEdge, plateFor, type SiloStyle } from "./siloStyle";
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
  score?: string; // a rating's score: Silo draws it beside its logo, on a plate of its own
};

export const MIN_STYLE_SIZE = 0.75;

/** sizeFor splits a size level as the plug-in does: Silo's own size from
 * 75% up, and below that smaller artwork in the badge images. */
export function sizeFor(level: number): { style: number; image: number } {
  return { style: Math.max(MIN_STYLE_SIZE, level), image: Math.min(1, level / MIN_STYLE_SIZE) };
}

const SPOTS = ["top-left", "left-edge", "bottom-left", "right-edge", "bottom-right"];

/** Poster draws a 2:3 poster card with badges where Silo puts them, at the
 * size Silo would draw them (its 185-unit reference card, scaled). silo is
 * how that Silo draws its own badges, when known; scores draws the ratings
 * larger than Silo does, for a small card; cover is artwork for the drawn
 * cover of a made-up title; wait draws a plain card until a title is known. */
export function Poster({
  badges, level = 1, silo, width = 210, title = "Preview", light = false, image, limits = true, scores = 1, cover, wait,
}: {
  badges: PosterBadge[]; level?: number; silo?: SiloStyle; width?: number; title?: string; light?: boolean; image?: string; limits?: boolean; scores?: number; cover?: { src: string; focus?: string }; wait?: boolean;
}) {
  // A picture that fails to load gets the drawn cover too.
  const [broken, setBroken] = useState("");
  useEffect(() => setBroken(""), [image]);
  const pic = image && broken !== image ? image : undefined;
  const { style, image: artScale } = sizeFor(level || 1);
  const unit = width / 185;
  const boxH = imageHeight(silo) * style * unit;
  const by: Record<string, PosterBadge[]> = {};
  for (const b of badges) {
    // Silo draws a stored top-right badge on the right rail.
    const spot = b.position === "top-right" ? "right-edge" : b.position && SPOTS.includes(b.position) ? b.position : "top-left";
    const list = (by[spot] ||= []);
    // A corner shows at most three badges and a rail four; Silo drops the rest.
    if (!limits || list.length < (spot.endsWith("-edge") ? 4 : 3)) list.push(b);
  }
  // Silo's own badges: a rating with its score, and a value without an image.
  const plate = (b: PosterBadge, spot: string) => {
    const side = !onEdge(silo) ? undefined : spot === "right-edge" ? "right" : spot === "left-edge" ? "left" : undefined;
    const { css, icon, mark } = plateFor(b.key, silo, unit * style * (b.score ? scores : 1), side);
    const name = (b.score && !b.image && MARKS[b.key]) || b.text || b.key;
    return (
      <span key={b.key} className="pc-plate" style={css} title={b.score ? `${name} ${b.score}` : name}>
        {b.score && b.image && <img src={b.image} alt={name} style={{ height: icon }} />}
        {b.score && !b.image && mark && <span className="pc-mark" style={mark}>{name}</span>}
        <span>{!b.score ? name : b.image || mark ? b.score : `${name} ${b.score}`}</span>
      </span>
    );
  };
  const group = (spot: string) =>
    by[spot] ? (
      <div className={"pc-group pc-" + spot + (onEdge(silo) && spot.endsWith("-edge") ? " tabs" : "")} style={{ gap: Math.max(2, 3 * unit) }}>
        {by[spot].map((b) => (b.score || !b.image ? plate(b, spot) : (
          <span key={b.key} className="pc-badge" style={{ height: boxH }}>
            <img src={b.image} alt={b.text || b.key} title={b.text || b.key} style={{ height: boxH * artScale, maxWidth: width * 0.6 }} />
          </span>
        )))}
      </div>
    ) : null;
  // Each side is one column, so a tall top-left stack pushes the edge
  // badges down instead of covering them.
  return (
    <div className={"poster-card" + (light ? " light" : "") + (pic ? " real" : "") + (wait ? " wait" : "")} style={{ width, height: width * 1.5 }} aria-label={title}>
      {pic ? <img className="pc-bg" src={pic} alt="" referrerPolicy="no-referrer" onError={() => setBroken(pic)} />
        : !light && !wait && <div className={"pc-cover" + (cover ? " art" : "")} style={{ background: cover ? `linear-gradient(transparent 40%, rgba(4,8,18,.75)), url("${cover.src}") ${cover.focus || "center"} / cover` : coverFor(title) }}><span style={{ fontSize: Math.max(13, width / 9) }}>{title}</span></div>}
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
