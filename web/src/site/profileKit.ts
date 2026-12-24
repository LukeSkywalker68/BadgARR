import type { PosterBadge } from "../shared/Poster";
import { artSrc } from "./art";
import { iconPosterBadges } from "./pages/RatingIcons";
import type { Assignment, Kit, LibraryValue, Look, RatingIconsState, RatingSetting } from "./types";

// What the profile page and its history share: the values a profile can
// name, and the badges a poster shows with it.

/** The language a code names, in English ("ja": Japanese). */
function languageName(code: string) {
  try {
    const n = new Intl.DisplayNames(["en"], { type: "language" }).of(code);
    return n && n !== code ? n : undefined;
  } catch {
    return undefined;
  }
}

/** withLibrary adds the values the user's Silo libraries have for the open
 * badges (their studios and networks, and languages and age ratings beyond
 * the listed ones) to the kit's values, and the values the profile has an
 * image for that the library no longer lists: Silo counts those too. */
export function withLibrary(kit: Kit, lib: Record<string, LibraryValue[]>, saved: Assignment[] = []): Kit {
  const have = new Set(kit.targets.map((t) => t.badge + "|" + t.key));
  const extra: Kit["targets"] = [];
  const add = (badge: string, key: string) => {
    if (!kit.open?.[badge] || have.has(badge + "|" + key)) return;
    have.add(badge + "|" + key);
    extra.push({ badge, key, label: badge === "original_language" ? languageName(key) || key : key });
  };
  for (const [badge, vals] of Object.entries(lib)) for (const v of vals) add(badge, v.key);
  for (const a of saved) {
    const i = a.target.indexOf("|");
    if (i > 0) add(a.target.slice(0, i), a.target.slice(i + 1));
  }
  return extra.length ? { ...kit, targets: [...kit.targets, ...extra] } : kit;
}

const SCORES: Record<string, string> = { rating_imdb: "8.4", rating_tmdb: "79%", rating_rt: "91%", rating_rt_audience: "88%" };

/** scoreOf shows a title's real score when its poster came from Silo: IMDb
 * out of 10, the others as a percentage. Rotten Tomatoes is always a
 * percentage; only TMDb may come out of 10. */
function scoreOf(id: string, ratings?: Record<string, number>) {
  const v = ratings?.[id];
  if (v === undefined) return SCORES[id];
  if (id === "rating_imdb") return v.toFixed(1);
  return `${Math.round(id === "rating_tmdb" && v <= 10 ? v * 10 : v)}%`;
}

/** pageOnlyOf lists the badges shown on title pages only (Studio and Network, on the Rating Icons page): off on posters. */
export const pageOnlyOf = (icons: RatingIconsState | null): string[] => (icons?.saved && icons.icons.titleBadges !== "off" ? icons.icons.pageOnly || [] : []);

/** placeOf is where a profile puts a badge. */
export const placeOf = (kit: Kit, positions: Record<string, string>, badge: string) => positions[badge] || kit.defaultPositions[badge] || "top-left";

/** The part of a profile that a poster shows. */
export type Shown = {
  assigned: Record<string, Assignment>; look: Look | null; positions: Record<string, string>;
  badgeOn: Record<string, boolean>; order: string[]; manageRatings: boolean; ratings: RatingSetting[];
};

/** posterBadgesOf lists the badges a poster shows with a profile: one value
 * of each badge, as a title with those values would. pick names the value to
 * show for a badge (its key); one without an image shows Silo's text. */
export function posterBadgesOf(p: Shown, kit: Kit, icons: RatingIconsState | null, scores?: Record<string, number>, pick?: (badge: string) => string | undefined): PosterBadge[] {
  const out: PosterBadge[] = [];
  const pageOnly = pageOnlyOf(icons);
  for (const badge of kit.order) {
    if (p.badgeOn[badge] === false || pageOnly.includes(badge)) continue; // turned off in Silo
    const of = kit.targets.filter((t) => t.badge === badge);
    const first = of.find((t) => p.assigned[badge + "|" + t.key]);
    if (!first) continue;
    const key = pick?.(badge);
    const t = of.find((t) => t.key === key) || first;
    const a = p.assigned[badge + "|" + t.key];
    out.push({ key: badge, image: a && artSrc(a, p.look), text: a ? a.name : t.label || t.key, position: placeOf(kit, p.positions, badge) });
  }
  if (icons?.saved) out.push(...iconPosterBadges(icons.icons, icons.dir, kit, (id) => scoreOf(id, scores)));
  else if (p.manageRatings)
    for (const r of p.ratings.filter((r) => r.enabled)) {
      const b = kit.ratings.find((x) => x.id === r.id)!;
      const logo = b.logos.find((l) => l.key === r.logo);
      out.push({ key: r.id, image: logo?.url, text: b.label.replace(/ \(.*\)$/, ""), position: r.position || b.defaultPosition, score: scoreOf(r.id, scores), rating: true });
    }
  // The profile's order, top to bottom where badges share a place; the
  // others follow in Silo's own order (the sort keeps theirs).
  const rank = (id: string) => {
    const i = p.order.indexOf(id);
    return i < 0 ? p.order.length + 1000 : i;
  };
  return out.sort((a, b) => rank(a.key) - rank(b.key));
}
