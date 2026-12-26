import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import type { RatingIcons } from "../site/types";
import ebertUp from "../assets/ratings/rogerebert-up.svg";
import ebertDown from "../assets/ratings/rogerebert-down.svg";
import ebertAltUp from "../assets/ratings/rogerebert-mdblist-up.png";
import ebertAltDown from "../assets/ratings/rogerebert-mdblist-down.png";

// A title's page in Silo's web player, as BadgARR dresses it (webplayer.js
// draws the real one): the previews on the Rating Icons page and on the
// plug-in's page in Silo.

/** PlayerTitle is a title on the preview: its scores on each site's own scale, by source. */
export type PlayerTitle = { title: string; scores: Record<string, number>; votes: Record<string, number>; rank?: number; /** places on the rank charts: [rank, places climbed] */ popular?: [number, number]; streaming?: [number, number]; voted?: [number, number]; /** a series */ tv?: boolean };

/** ageMarkStyle crops an age rating mark to itself, at the height h (a CSS length). */
export type AgeMark = { src: string; label: string; title: string; ratio?: number; plate?: boolean };
export function ageMarkStyle(m: AgeMark, h: string): React.CSSProperties | undefined {
  const plate = m.plate ? { background: "#fff", borderRadius: "50%" } : {};
  if (m.ratio) return { width: `calc(${h} * ${m.ratio})`, objectFit: "cover", objectPosition: "left center", ...plate };
  return m.plate ? plate : undefined;
}

export type Mode = "logo" | "mdblist" | "text" | "hide";
export const MODES: [Mode, string][] = [["logo", "Official"], ["mdblist", "Alternative"], ["text", "Text"], ["hide", "Hidden"]];

/** The sources, with Silo's text mark, the poster badge they set (if any) and their icon files.
 * local: not in Silo Rating Icons; BadgARR's own web player script draws its icons (Roger Ebert: a solid
 * gold thumb on a black badge with a gold ring, or MDBList's thumbs). */
export const SOURCES: { id: string; name: string; mark: string; badge?: string; logo: string; alt: string; local?: boolean }[] = [
  { id: "imdb", name: "IMDb", mark: "IMDb", badge: "rating_imdb", logo: "imdb.svg", alt: "mdblist/imdb.svg" },
  { id: "tmdb", name: "TMDB", mark: "TMDB", badge: "rating_tmdb", logo: "tmdb.svg", alt: "mdblist/tmdb.svg" },
  { id: "rt_critic", name: "Rotten Tomatoes critics", mark: "RT", badge: "rating_rt", logo: "rt_fresh.png", alt: "mdblist/rotten-tomatoes.svg" },
  { id: "rt_audience", name: "Rotten Tomatoes audience", mark: "RT Audience", badge: "rating_rt_audience", logo: "rt_audience_fresh.svg", alt: "mdblist/popcorn.svg" },
  { id: "metacritic", name: "Metacritic", mark: "Metacritic", logo: "metacritic.svg", alt: "mdblist/metacritic.svg" },
  { id: "letterboxd", name: "Letterboxd", mark: "Letterboxd", logo: "letterboxd.png", alt: "mdblist/letterboxd.svg" },
  { id: "trakt", name: "Trakt", mark: "Trakt", logo: "trakt.svg", alt: "mdblist/trakt.svg" },
  { id: "tvdb", name: "TheTVDB", mark: "TVDB", logo: "tvdb.svg", alt: "mdblist/tvdb.svg" },
  { id: "rogerebert", name: "Roger Ebert", mark: "Roger Ebert", logo: ebertUp, alt: ebertAltUp, local: true },
];
// The userscript's own sizes for official logos that look large beside the round icons.
const DEFAULT_SCALES: Record<string, number> = { imdb: 0.9, tmdb: 0.9, letterboxd: 0.8 };
const FRESH_AT = 60;

export function scoreText(id: string, v: number) {
  if (id === "imdb" || id === "tvdb" || id === "letterboxd" || id === "rogerebert") return v.toFixed(1);
  if (id === "metacritic") return String(Math.round(v));
  return `${Math.round(v)}%`;
}

export const modeOf = (ri: RatingIcons, id: string): Mode => (ri.modes[id] as Mode) || "logo";
export const scaleKey = (id: string, mode: Mode) => (id !== "top250" && mode === "mdblist" ? id + "@alt" : id);
export function scaleOf(ri: RatingIcons, id: string, mode: Mode) {
  const k = ri.scales[scaleKey(id, mode)];
  if (k > 0) return k;
  return mode === "logo" ? DEFAULT_SCALES[id] || 1 : 1;
}

/** iconURL is the picture a source shows for a score: Roger Ebert's thumb is up from 3 stars of 4. */
export function iconURL(ri: RatingIcons, dir: string, id: string, mode: Mode, score: number, counted?: Counted) {
  if (id === "rogerebert") return mode === "mdblist" ? (score >= 3 ? ebertAltUp : ebertAltDown) : score >= 3 ? ebertUp : ebertDown;
  return dir + iconFile(ri, id, mode, score, counted);
}

/** Counted is the reviews behind a score, which Reception asks of Rotten Tomatoes' awards. */
type Counted = { votes: number; tv?: boolean };

/** iconFile is the picture a source shows for a score, the way the userscript picks it; with counted, the way Reception does (iconFor in webplayer.js). */
export function iconFile(ri: RatingIcons, id: string, mode: Mode, score: number, counted?: Counted) {
  const s = SOURCES.find((x) => x.id === id)!;
  const alt = mode === "mdblist";
  if (id === "rt_critic") {
    if (ri.certifiedFresh && score >= ri.certifiedFreshAt && (!counted || counted.votes >= (counted.tv ? 20 : 80))) return alt ? "mdblist/certified-fresh.svg" : "rt_certified.svg";
    if (score < FRESH_AT) return alt ? "mdblist/rotten.svg" : "rt_rotten.png";
  }
  if (id === "rt_audience") {
    if (ri.verifiedHot && score >= ri.verifiedHotAt && (!counted || (!counted.tv && counted.votes >= 500))) return alt ? "mdblist/popcorn-hot.svg" : "rt_verified_hot.svg";
    if (score < FRESH_AT) return "rt_audience_rotten.svg"; // the alternatives have no spilled popcorn
  }
  return alt ? s.alt : s.logo;
}

/** markHeight is a Reception mark's height in pixels at an overall icon size of 1 (markHeight in webplayer.js). */
function markHeight(ri: RatingIcons, id: string, mode: Mode, score: number, counted: Counted) {
  if (mode === "text" || mode === "hide") return 14;
  const k = scaleOf(ri, id, mode);
  if (id === "metacritic" && ri.mustSee && score >= ri.mustSeeAt) return 24 * k;
  const award = /certified|hot/.test(id === "rogerebert" ? "" : iconFile(ri, id, mode, score, counted));
  return (award ? 28 : 14) * k;
}

function PreviewRow({ ri, dir, sample, top }: { ri: RatingIcons; dir: string; sample: PlayerTitle; top?: ReactNode }) {
  const base = 14;
  return (
    <div className="ri-row">
      <b>{sample.title}</b>
      {top}
      <div className="ri-marks">
        {SOURCES.map((s) => {
          const mode = modeOf(ri, s.id);
          const v = sample.scores[s.id];
          if (mode === "hide" || v == null) return null;
          const h = Math.round(base * ri.scale * scaleOf(ri, s.id, mode));
          return (
            <span className="ri-m" key={s.id}>
              {mode === "text" ? <span className="ri-mark">{s.mark}</span> : <img src={iconURL(ri, dir, s.id, mode, v)} alt={s.name} style={{ height: h }} />}
              <span>{scoreText(s.id, v)}</span>
              {s.id === "imdb" && ri.top250 && sample.rank && <Top250 ri={ri} rank={sample.rank} h={Math.round(base * ri.scale * 0.9 * (ri.scales.top250 || 1))} />}
              {s.id === "metacritic" && ri.mustSee && v >= ri.mustSeeAt && <img src={dir + "metacritic_must_see.png"} alt="Must-See" style={{ height: h }} />}
            </span>
          );
        })}
      </div>
    </div>
  );
}

/** receptionText is a score the way the Reception look shows it: the number, then its scale. */
function receptionText(id: string, v: number): [string, string] {
  if (id === "imdb" || id === "tvdb") return [v.toFixed(1), "/10"];
  if (id === "letterboxd") return [v.toFixed(1), "/5"];
  if (id === "rogerebert") return [v.toFixed(1), "/4"];
  if (id === "rt_critic" || id === "rt_audience" || id === "trakt") return [String(Math.round(v)), "%"];
  return [String(Math.round(v)), "/100"];
}

export function votesText(n: number) {
  const short = (v: number) => v.toFixed(1).replace(/\.0$/, "");
  if (n >= 1e6) return short(n / 1e6) + "M votes";
  if (n >= 1e3) return short(n / 1e3) + "K votes";
  return `${n} ${n === 1 ? "vote" : "votes"}`;
}

/** Metacritic's own award badges, MDBList's icon and the one it has for JustWatch, from their sites (webplayer.js has them too). */
const mustBadge = (tv?: boolean) => `https://www.metacritic.com/a/neutron/nodev4/images/logos/badge/must-${tv ? "watch" : "see"}.svg`;
export const MUST_SEE = mustBadge();
export const MDBLIST_ICON = "https://mdblist.com/static/mdblist.png";
export const JUSTWATCH_ICON = "https://mdblist.com/static/justwatch.png";

/** Picture is an image from its own site, or plain when it does not load. */
function Picture({ src, alt, style, plain }: { src: string; alt: string; style: React.CSSProperties; plain: ReactNode }) {
  const [failed, setFailed] = useState(false);
  if (failed) return <>{plain}</>;
  return <img src={src} alt={alt} referrerPolicy="no-referrer" style={style} onError={() => setFailed(true)} />;
}

/** metaColor is Metacritic's colour for a movie's or series' Metascore (metaClass in webplayer.js). */
const metaColor = (v: number) => (Math.round(v) >= 61 ? "" : Math.round(v) >= 40 ? " mixed" : " low");

/** rowFit is the gap and size with which n ratings fit on one row (rowFit in webplayer.js). */
function rowFit(n: number, room: number, width: (size: number) => number) {
  if (n < 2) return { gap: 26, size: 1 };
  for (let percent = 100; percent >= 85; percent -= 3) {
    const gap = Math.floor(((room - width(percent / 100)) / (n - 1)) * 10) / 10;
    if (gap >= 16) return { gap: Math.min(gap, 26), size: percent / 100 };
  }
  return { gap: 26, size: 1 };
}

/** fitRow keeps a preview's ratings on one row, as the web player does (fitRow in webplayer.js). */
function fitRow(block: HTMLElement) {
  const list = block.querySelector<HTMLElement>(".rcp-list");
  if (!list?.offsetWidth) return;
  const room = list.getBoundingClientRect().width, zoom = room / list.offsetWidth; // the devices are drawn smaller
  const resize = (size: number) => block.style.setProperty("--rcp-k", String(size));
  const fit = rowFit(list.children.length, room / zoom, (size) => {
    resize(size);
    return Array.from(list.children).reduce((sum, r) => sum + r.getBoundingClientRect().width, 0) / zoom;
  });
  resize(fit.size);
  list.style.setProperty("--rcp-gap", fit.gap + "px");
}

/** px is a length of the Reception preview, which fitRow can make smaller. */
const px = (n: number) => `calc(var(--rcp-k, 1) * ${+n.toFixed(2)}px)`;

/** ReceptionPreview is a title page with the Reception look (webplayer/webplayer.js draws the real one). */
function ReceptionPreview({ ri, dir, sample, top }: { ri: RatingIcons; dir: string; sample: PlayerTitle; top?: ReactNode }) {
  const base = 14; // as the web player: icons and scores 14px times the overall size
  const imdb = modeOf(ri, "imdb");
  const meta = modeOf(ri, "metacritic");
  const mustSee = ri.mustSee && meta !== "hide" && sample.scores.metacritic != null && sample.scores.metacritic >= ri.mustSeeAt;
  const must = sample.tv ? "Must-Watch" : "Must-See";
  const small = px(Math.round(ri.scale * markHeight(ri, "imdb", imdb, 0, { votes: 0 }))); // a rank's icon is as tall as IMDb's
  const marks = SOURCES.flatMap((s) => {
    const mode = modeOf(ri, s.id), v = sample.scores[s.id];
    return mode === "hide" || v == null ? [] : [{ s, mode, v, votes: sample.votes[s.id], tall: markHeight(ri, s.id, mode, v, { votes: sample.votes[s.id] || 0, tv: sample.tv }) }];
  });
  // As tall as the row's tallest mark, so the scores share one line and the vote counts another.
  const box = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const block = box.current;
    if (!block) return;
    fitRow(block);
    // Again when an icon loads or the page's width changes.
    let frame = 0;
    const watch = new ResizeObserver(() => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => fitRow(block));
    });
    block.querySelectorAll(".rcp-list, .rcp-r").forEach((n) => watch.observe(n));
    return () => {
      cancelAnimationFrame(frame);
      watch.disconnect();
    };
  });
  const line = Math.max(14, ...marks.map((m) => Math.max(m.tall, m.s.id === "metacritic" && ri.metaColors !== false ? 19.6 : 14)));
  const imdbMark = imdb === "text" ? <span className="rcp-mark">IMDb</span> : <img src={dir + (imdb === "mdblist" ? "mdblist/imdb.svg" : "imdb.svg")} alt="IMDb" style={{ height: small }} />;
  // The title's ranks, on a line of their own.
  const ranks: { key: string; mark: ReactNode; rank: number; up: number; words: string }[] = [];
  if (ri.top250 && sample.rank && imdb !== "hide") ranks.push({ key: "top", mark: imdbMark, rank: sample.rank, up: 0, words: "Top 250" });
  if (ri.popularRank !== false && sample.popular && imdb !== "hide") ranks.push({ key: "popular", mark: imdbMark, rank: sample.popular[0], up: sample.popular[1], words: "Popular" });
  if (ri.streamingRank !== false && sample.streaming)
    ranks.push({
      key: "streaming", rank: sample.streaming[0], up: sample.streaming[1], words: "Streaming",
      mark: <Picture src={JUSTWATCH_ICON} alt="JustWatch" style={{ height: small }} plain={<span className="rcp-mark">JustWatch</span>} />,
    });
  if (ri.votedRank !== false && sample.voted)
    ranks.push({
      key: "voted", rank: sample.voted[0], up: sample.voted[1], words: "Most voted",
      mark: <Picture src={MDBLIST_ICON} alt="MDBList" style={{ height: small, transform: "scale(1.5)" }} plain={<span className="rcp-mark">MDBList</span>} />,
    });
  return (
    <div className="ri-row rcp" ref={box}>
      <b>{sample.title}</b>
      {top}
      <div className="rcp-h">Reception</div>
      <div className="rcp-list">
        {marks.map(({ s, mode, v, votes, tall }) => {
          const [num, unit] = receptionText(s.id, v);
          const h = px(Math.round(tall * ri.scale));
          return (
            <div className="rcp-r" key={s.id} title={s.name}>
              <div className="rcp-top" style={{ minHeight: px(line * ri.scale) }}>
                {s.id === "metacritic" && mustSee ? (
                  mode === "text" ? (
                    <span className="rcp-mark">{s.mark} {must}</span>
                  ) : (
                    <Picture src={mustBadge(sample.tv)} alt={`${s.name} ${must}`} style={{ height: h }}
                      plain={<img src={dir + (sample.tv ? "metacritic_must_watch.png" : "metacritic_must_see.png")} alt={`${s.name} ${must}`} style={{ height: h }} />} />
                  )
                ) : mode === "text" ? (
                  <span className="rcp-mark">{s.mark}</span>
                ) : (
                  <img src={iconURL(ri, dir, s.id, mode, v, { votes: votes || 0, tv: sample.tv })} alt={s.name} style={{ height: h }} />
                )}
                <span className="rcp-score" style={{ fontSize: px(base * ri.scale) }}>{s.id === "metacritic" && ri.metaColors !== false ? <span className={"rcp-meta" + metaColor(v)}>{num}</span> : num}<small style={{ fontSize: px(7.5 * ri.scale) }}>{unit}</small></span>
              </div>
              {votes ? <span className="rcp-votes">{votesText(votes)}</span> : null}
            </div>
          );
        })}
      </div>
      {ranks.length > 0 && (
        <div className="rcp-awards">
          {ranks.map((r) => (
            <div className="rcp-rank" key={r.key} style={{ fontSize: px(12 * ri.scale) }}>
              {r.mark}
              <b style={{ fontSize: px(base * ri.scale) }}>#{r.rank}</b>
              <span>{r.words}</span>
              {r.up !== 0 && <span className={r.up > 0 ? "up" : "down"}>{r.up > 0 ? "▲" : "▼"}{Math.abs(r.up)}</span>}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

function Top250({ ri, rank, h }: { ri: RatingIcons; rank: number; h: number }) {
  if (ri.top250Style === "badge") return <span className="ri-top" style={{ height: h, fontSize: h * 0.62 }}>#{rank}</span>;
  return (
    <>
      <span className="ri-top" style={{ height: h, fontSize: h * 0.5 }}>Top 250</span>
      <span>#{rank}</span>
    </>
  );
}

/** PlayerPage is the title's page in the chosen look. */
export function PlayerPage(p: { ri: RatingIcons; dir: string; sample: PlayerTitle; top?: ReactNode }) {
  return p.ri.look === "reception" ? <ReceptionPreview {...p} /> : <PreviewRow {...p} />;
}

const CalIcon = () => (
  <svg viewBox="0 0 24 24" aria-hidden="true"><rect x="3.5" y="5" width="17" height="15.5" rx="2.5" /><path d="M3.5 10h17M8 3v4M16 3v4" /></svg>
);
const ClockIcon = () => (
  <svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="8.5" /><path d="M12 7.5V12l3 2" /></svg>
);
const SeasonsIcon = () => (
  <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 3.5 3.5 8 12 12.5 20.5 8z" /><path d="M3.5 12 12 16.5 20.5 12" /><path d="M3.5 16 12 20.5 20.5 16" /></svg>
);
const EpisodesIcon = () => (
  <svg viewBox="0 0 24 24" aria-hidden="true"><rect x="3" y="5" width="18" height="14" rx="2.5" /><path d="M10 9.2v5.6l4.6-2.8z" /></svg>
);

const badgeScale = (k: number | undefined, unset: number) => (k && k >= 0.8 && k <= 2 ? k : unset);
/** badgeScales are the badge row's and the chips' heights in Silo's chip heights. */
export function badgeScales(ri: RatingIcons): { badge: number; chip: number } {
  const badge = badgeScale(ri.badgeSize, 1);
  return { badge, chip: badgeScale(ri.chipSize, badge) };
}

/** runtimeText is a runtime the way Silo's chip has it: 2H 4M. */
function runtimeText(min: number) {
  const h = Math.floor(min / 60), m = Math.round(min % 60);
  return [h && `${h}H`, m && `${m}M`].filter(Boolean).join(" ");
}

/** TitleBadges is the title page's badges as the web player draws them
 * (webplayer.js): the year, age rating, runtime and a series' counts, then
 * the badge images (children). Silo's chips are about 26px tall at 1x. */
export function TitleBadges({ ri, year, rating, mark, runtime, seasons, episodes, children }: {
  ri: RatingIcons; year?: number; rating?: string; mark?: AgeMark; runtime?: number; seasons?: number; episodes?: number; children?: ReactNode;
}) {
  const { badge, chip } = badgeScales(ri);
  return (
    <div className="tb" style={{ "--bgr-h": Math.round(26 * badge) + "px", "--bgr-ch": Math.round(26 * chip) + "px" } as React.CSSProperties}>
      <div className="tb-line tb-chips">
        {!!year && <span className="tb-chip"><CalIcon />{year}</span>}
        {mark ? <img src={mark.src} alt={mark.label} title={mark.title} style={ageMarkStyle(mark, "var(--bgr-h)")} /> : rating && <span className="tb-chip">{rating}</span>}
        {!!runtime && <span className="tb-chip"><ClockIcon />{runtimeText(runtime)}</span>}
        {!!seasons && <span className="tb-chip"><SeasonsIcon />{seasons} {seasons === 1 ? "Season" : "Seasons"}</span>}
        {!!episodes && <span className="tb-chip"><EpisodesIcon />{episodes} {episodes === 1 ? "Episode" : "Episodes"}</span>}
      </div>
      {children && <div className="tb-line">{children}</div>}
    </div>
  );
}
