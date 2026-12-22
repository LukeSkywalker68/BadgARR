import type { ReactNode } from "react";
import type { RatingIcons } from "../site/types";
import ebertUp from "../assets/ratings/rogerebert-up.svg";
import ebertDown from "../assets/ratings/rogerebert-down.svg";
import ebertAltUp from "../assets/ratings/rogerebert-mdblist-up.png";
import ebertAltDown from "../assets/ratings/rogerebert-mdblist-down.png";

// A title's page in Silo's web player, as BadgARR dresses it (webplayer.js
// draws the real one): the previews on the Rating Icons page and on the
// plug-in's page in Silo.

/** PlayerTitle is a title on the preview: its scores on each site's own scale, by source. */
export type PlayerTitle = { title: string; scores: Record<string, number>; votes: Record<string, number>; rank?: number };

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
export function iconURL(ri: RatingIcons, dir: string, id: string, mode: Mode, score: number) {
  if (id === "rogerebert") return mode === "mdblist" ? (score >= 3 ? ebertAltUp : ebertAltDown) : score >= 3 ? ebertUp : ebertDown;
  return dir + iconFile(ri, id, mode, score);
}

/** iconFile is the picture a source shows for a score, the way the userscript picks it. */
export function iconFile(ri: RatingIcons, id: string, mode: Mode, score: number) {
  const s = SOURCES.find((x) => x.id === id)!;
  const alt = mode === "mdblist";
  if (id === "rt_critic") {
    if (ri.certifiedFresh && score >= ri.certifiedFreshAt) return alt ? "mdblist/certified-fresh.svg" : "rt_certified.svg";
    if (score < FRESH_AT) return alt ? "mdblist/rotten.svg" : "rt_rotten.png";
  }
  if (id === "rt_audience") {
    if (ri.verifiedHot && score >= ri.verifiedHotAt) return alt ? "mdblist/popcorn-hot.svg" : "rt_verified_hot.svg";
    if (score < FRESH_AT) return "rt_audience_rotten.svg"; // the alternatives have no spilled popcorn
  }
  return alt ? s.alt : s.logo;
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

/** ReceptionPreview is a title page with the Reception look (webplayer/reception.js draws the real one). */
function ReceptionPreview({ ri, dir, sample, top }: { ri: RatingIcons; dir: string; sample: PlayerTitle; top?: ReactNode }) {
  const base = 14; // as the web player: icons and scores 14px times the overall size
  // The awards line: the IMDb Top 250 rank and Metacritic's Must-See, each with its source's mark.
  const rank = !!(ri.top250 && sample.rank && modeOf(ri, "imdb") !== "hide");
  const meta = modeOf(ri, "metacritic");
  const mustSee = ri.mustSee && meta !== "hide" && sample.scores.metacritic != null && sample.scores.metacritic >= ri.mustSeeAt;
  const award = (id: string, name: string) => {
    const mode = modeOf(ri, id);
    const src = SOURCES.find((x) => x.id === id)!;
    return mode === "text" ? <span className="rcp-mark">{name}</span> : <img src={dir + (mode === "mdblist" ? src.alt : src.logo)} alt={name} style={{ height: Math.round(10 * ri.scale) }} />;
  };
  return (
    <div className="ri-row rcp">
      <b>{sample.title}</b>
      {top}
      <div className="rcp-h">Reception</div>
      <div className="rcp-list">
        {SOURCES.map((s) => {
          const mode = modeOf(ri, s.id);
          const v = sample.scores[s.id];
          if (mode === "hide" || v == null) return null;
          const [num, unit] = receptionText(s.id, v);
          const h = Math.round(base * ri.scale * scaleOf(ri, s.id, mode));
          const votes = sample.votes[s.id];
          return (
            <div className="rcp-r" key={s.id} title={s.name}>
              <div className="rcp-top">
                {mode === "text" ? <span className="rcp-mark">{s.mark}</span> : <img src={iconURL(ri, dir, s.id, mode, v)} alt={s.name} style={{ height: h }} />}
                <span className="rcp-score" style={{ fontSize: base * ri.scale }}>{num}<small style={{ fontSize: 7.5 * ri.scale }}>{unit}</small></span>
              </div>
              {votes ? <span className="rcp-votes">{votesText(votes)}</span> : null}
            </div>
          );
        })}
      </div>
      {(rank || mustSee) && (
        <div className="rcp-awards">
          {rank && (
            <div className="rcp-rank">
              {award("imdb", "IMDb")}
              <b>#{sample.rank}</b>
              <span>Top 250</span>
            </div>
          )}
          {mustSee && (
            <div className="rcp-rank">
              {award("metacritic", "Metacritic")}
              <b>Must-See</b>
            </div>
          )}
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
