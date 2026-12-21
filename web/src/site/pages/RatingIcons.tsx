import { useEffect, useState } from "react";
import { Icon } from "../../shared/icons";
import { copyText } from "../../shared/format";
import { errText } from "../../shared/api";
import { Poster, type PosterBadge } from "../../shared/Poster";
import { api, useApp, useLoad } from "../state";
import { NeedUser } from "../App";
import { svgToPng } from "../svg";
import { artSrc, fallback, useArtRedraw } from "../art";
import type { Assignment, Kit, Look, Profile, ProfileSummary, RatingIcons, RatingIconsState, Server } from "../types";
import { AGE_BOARDS, AGE_CREDITS, AGE_KIT_URL, ageBoard, ageBoardMarks, ageMarkStyle, ageSampleMark, type AgeMarkPic } from "../ageRatings";
import ebertUp from "../../assets/ratings/rogerebert-up.svg";
import ebertDown from "../../assets/ratings/rogerebert-down.svg";
import ebertAltUp from "../../assets/ratings/rogerebert-mdblist-up.png";
import ebertAltDown from "../../assets/ratings/rogerebert-mdblist-down.png";

// One set of rating icons for all the user's Silo servers: Silo's poster
// rating badges (every Silo app, set by the plug-in) and the settings of
// the Silo Rating Icons userscript (the web player), which BadgARR's add-on
// loads into it. The choices mirror that userscript's own panel.

const USERSCRIPT = "https://raw.githubusercontent.com/jonatronnn/silo-rating-icons/main/silo-rating-icons.user.js";
const USERSCRIPT_HOME = "https://github.com/jonatronnn/silo-rating-icons";
const EXTRA_RATINGS = "https://github.com/jonatronnn/silo-extra-ratings";

type Mode = "logo" | "mdblist" | "text" | "hide";
const MODES: [Mode, string][] = [["logo", "Official"], ["mdblist", "Alternative"], ["text", "Text"], ["hide", "Hidden"]];

/** The sources, with Silo's text mark, the poster badge they set (if any) and their icon files.
 * local: not in Silo Rating Icons; BadgARR's own web player script draws its icons (Roger Ebert: a solid
 * gold thumb on a black badge with a gold ring, or MDBList's thumbs). */
const SOURCES: { id: string; name: string; mark: string; badge?: string; logo: string; alt: string; local?: boolean }[] = [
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

/** Two made-up titles for the preview: one well liked, one not, each score on its site's own scale. */
const SAMPLES: { title: string; scores: Record<string, number>; votes: Record<string, number>; rank?: number }[] = [
  {
    title: "Northern Lights (2025)", rank: 43,
    scores: { imdb: 8.5, tmdb: 82, rt_critic: 93, rt_audience: 95, metacritic: 84, letterboxd: 4.2, trakt: 86, tvdb: 8.4, rogerebert: 3.5 },
    votes: { imdb: 412000, tmdb: 3900, rt_critic: 286, rt_audience: 2500, metacritic: 52, letterboxd: 304400, trakt: 1800 },
  },
  {
    title: "Paper Moon Club (2025)",
    scores: { imdb: 5.1, tmdb: 56, rt_critic: 38, rt_audience: 49, metacritic: 41, letterboxd: 2.3, trakt: 54, tvdb: 5.6, rogerebert: 1.5 },
    votes: { imdb: 18300, tmdb: 392, rt_critic: 61, rt_audience: 1000, metacritic: 21, letterboxd: 9100, trakt: 240 },
  },
];

function scoreText(id: string, v: number) {
  if (id === "imdb" || id === "tvdb" || id === "letterboxd" || id === "rogerebert") return v.toFixed(1);
  if (id === "metacritic") return String(Math.round(v));
  return `${Math.round(v)}%`;
}

const modeOf = (ri: RatingIcons, id: string): Mode => (ri.modes[id] as Mode) || "logo";
const scaleKey = (id: string, mode: Mode) => (id !== "top250" && mode === "mdblist" ? id + "@alt" : id);
function scaleOf(ri: RatingIcons, id: string, mode: Mode) {
  const k = ri.scales[scaleKey(id, mode)];
  if (k > 0) return k;
  return mode === "logo" ? DEFAULT_SCALES[id] || 1 : 1;
}

/** iconURL is the picture a source shows for a score: Roger Ebert's thumb is up from 3 stars of 4. */
function iconURL(ri: RatingIcons, dir: string, id: string, mode: Mode, score: number) {
  if (id === "rogerebert") return mode === "mdblist" ? (score >= 3 ? ebertAltUp : ebertAltDown) : score >= 3 ? ebertUp : ebertDown;
  return dir + iconFile(ri, id, mode, score);
}

/** iconFile is the picture a source shows for a score, the way the userscript picks it. */
function iconFile(ri: RatingIcons, id: string, mode: Mode, score: number) {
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

export function RatingIconsPage() {
  const { me } = useApp();
  const { data, error } = useLoad(async () => {
    if (!me.user) return null;
    const [state, kit] = await Promise.all([api.get<RatingIconsState>("/api/rating-icons"), api.get<Kit>("/api/targets")]);
    return { state, kit };
  }, [me.user]);
  if (!me.user) return <NeedUser what="choose your rating icons" />;
  if (error) return <div className="empty">{error.message}</div>;
  if (!data) return <p className="muted">Loading…</p>;
  return <Editor initial={data.state} kit={data.kit} />;
}

function Editor({ initial, kit }: { initial: RatingIconsState; kit: Kit }) {
  const { toast } = useApp();
  const [state, setState] = useState(initial);
  const [ri, setRi] = useState<RatingIcons>(() => withMaps(initial.icons));
  const [dirty, setDirty] = useState(!initial.saved);
  const [saving, setSaving] = useState(false);
  const [msg, setMsg] = useState("");
  // The add-on's Silo addresses as typed: saved as a list.
  const [sites, setSites] = useState(() => (initial.icons.addonSites || []).join(", "));
  const dir = state.dir;
  const change = (patch: Partial<RatingIcons>) => {
    setRi((cur) => ({ ...cur, ...patch }));
    setDirty(true);
    setMsg("");
  };
  const setMode = (id: string, mode: Mode) => change({ modes: { ...ri.modes, [id]: mode } });
  const setScale = (key: string, v: number) => change({ scales: { ...ri.scales, [key]: v } });
  const setPos = (badge: string, pos: string) => change({ positions: { ...ri.positions, [badge]: pos } });
  const titleImgs = useTitleImages();

  // Warn before leaving with unsaved changes.
  useEffect(() => {
    if (!dirty) return;
    const stop = (e: BeforeUnloadEvent) => e.preventDefault();
    globalThis.addEventListener("beforeunload", stop);
    return () => globalThis.removeEventListener("beforeunload", stop);
  }, [dirty]);

  const save = async () => {
    setSaving(true);
    setMsg("");
    try {
      // Silo takes no SVG: the browser draws each SVG logo the posters use as PNG.
      const drawn: Record<string, string> = { ...ri.drawn };
      if (ri.posters)
        for (const s of SOURCES.filter((x) => x.badge)) {
          const mode = modeOf(ri, s.id);
          if (mode !== "logo" && mode !== "mdblist") continue;
          const key = `${posterPrefix(s.id)}-${mode === "logo" ? "Official" : "Alt"}`;
          const logo = kit.ratings.find((b) => b.id === s.badge)?.logos.find((l) => l.key === key);
          if (logo?.svg && !drawn[key]) {
            setMsg(`Drawing the ${s.name} logo for Silo's posters…`);
            try {
              drawn[key] = await svgToPng(logo.url);
            } catch (e) {
              throw new Error(`The ${s.name} logo could not be drawn: ${errText(e)}`);
            }
          }
        }
      const saved = await api.put<RatingIconsState>("/api/rating-icons", { icons: { ...ri, drawn } });
      setState(saved);
      setRi(withMaps(saved.icons));
      setDirty(false);
      setMsg("Saved. Silo's posters change at the plug-in's next check; the web player at its next load.");
      toast("Rating icons saved.");
    } catch (e) {
      setMsg(errText(e));
    }
    setSaving(false);
  };
  const newLink = async () => {
    if (!confirm("Make a new add-on address? The add-on installed now stops getting your changes, so install it again from the new address.")) return;
    try {
      setState(await api.post<RatingIconsState>("/api/rating-icons/addon"));
      toast("New add-on address made.");
    } catch (e) {
      toast(errText(e));
    }
  };

  const look = ri.look === "reception" ? "reception" : "row";
  const titleBadges = ri.titleBadges !== "off";
  const pageOnly = (ri.pageOnly || []).filter((b) => b === "studio" || b === "network");
  const badgeSize = ri.badgeSize && ri.badgeSize >= 0.8 && ri.badgeSize <= 2 ? ri.badgeSize : 1;
  const chipSize = ri.chipSize && ri.chipSize >= 0.8 && ri.chipSize <= 2 ? ri.chipSize : badgeSize;
  const board = ageBoard(ri.ageBoard);
  const fromCommons = AGE_BOARDS.filter((b) => b.from);
  const posterBadges = iconPosterBadges(ri, dir, kit, (badge) => {
    const s = SOURCES.find((x) => x.badge === badge);
    return s ? scoreText(s.id, SAMPLES[0].scores[s.id]) : undefined;
  });

  return (
    <>
      <div className="phead">
        <div className="grow">
          <h1>Rating Icons</h1>
          <p>
            One set of rating icons for all your Silo servers. IMDb, TMDB and Rotten Tomatoes go on Silo's posters in every Silo app; everything here also goes to
            Silo's web player through{" "}
            <a href={USERSCRIPT_HOME} target="_blank" rel="noopener">Silo Rating Icons</a>.
          </p>
        </div>
        <div className="ri-save">
          <button className="btn primary" onClick={() => void save()} disabled={saving}>{saving ? "Saving…" : dirty ? "Save rating icons" : "Saved"}</button>
        </div>
      </div>
      {msg && <div className={"msg" + (/^Saved/.test(msg) || /…$/.test(msg) ? "" : " bad")} style={{ marginBottom: 16 }}>{msg}</div>}
      {!state.saved && (
        <div className="msg warn" style={{ marginBottom: 16 }}>
          Not saved yet. These start from your profiles' rating badges; once you save, this page sets the rating badges for all your Silo servers.
        </div>
      )}

      <div className="layout">
        <div className="stackp">
          <section className="panel">
            <div className="phd"><h2>Preview</h2><span className="muted small">Made-up titles</span></div>
            <div className="ri-look">
              <span>Title pages in the web player</span>
              <div className="seg" role="group" aria-label="Ratings look">
                <button className={look === "row" ? "on" : ""} aria-pressed={look === "row"} onClick={() => change({ look: "row" })}>Silo's row</button>
                <button className={look === "reception" ? "on" : ""} aria-pressed={look === "reception"} onClick={() => change({ look: "reception" })}>Reception</button>
              </div>
            </div>
            <div className="ri-look">
              <span title="Year, age rating, runtime and a series' seasons and episodes as badges, and the images your profile gives Silo's poster badges for the title (4K, Dolby Vision, Atmos, its studio or network...) right above the ratings.">
                Title page badges
              </span>
              <div className="seg" role="group" aria-label="Title page badges">
                <button className={titleBadges ? "on" : ""} aria-pressed={titleBadges} onClick={() => change({ titleBadges: "on" })}>Show</button>
                <button className={!titleBadges ? "on" : ""} aria-pressed={!titleBadges} onClick={() => change({ titleBadges: "off" })}>Hide</button>
              </div>
            </div>
            {titleBadges && (
              <>
                <div className="ri-age">
                  <label className="ri-look" style={{ marginBottom: 8 }}>
                    <span title="Silo shows a title's age rating as text, like PG-13, 16 or R-13. Every country's official marks are used; this country wins when a rating fits several and the title doesn't say which.">
                      Age ratings: first
                    </span>
                    <select className="field" style={{ width: "auto" }} value={board.id} onChange={(e) => change({ ageBoard: e.target.value })} aria-label="Age ratings: country first">
                      {AGE_BOARDS.map((b) => (
                        <option key={b.id} value={b.id}>{b.country}: {b.systems.map((s) => s.name).join(", ")}</option>
                      ))}
                    </select>
                  </label>
                  <p className="muted small" style={{ margin: "0 0 8px" }}>
                    Every country's official marks are used, so PG-13, TV-MA, R-13, FSK 16 or Livre each find their own. A rating several countries
                    share (16, PG) goes to the title's own country, then its original language, then the country picked here. A rating with no mark
                    (NR) uses your profile's Age rating badge image when that badge is on, else Silo's own chip.
                  </p>
                  <details className="ri-allmarks">
                    <summary>All marks ({AGE_BOARDS.length} countries)</summary>
                    {[board, ...AGE_BOARDS.filter((b) => b.id !== board.id)].map((b) => (
                      <div key={b.id} className="ri-board">
                        <span className="ri-board-t"><b>{b.country}</b><span>{b.systems.map((s) => s.name).join(", ")}</span></span>
                        <span className="ri-marks">
                          {ageBoardMarks(b).map((m) => <img key={m.key} src={m.src} alt={m.label} title={m.title} style={ageMarkStyle(m, "18px")} />)}
                        </span>
                      </div>
                    ))}
                  </details>
                  <p className="muted small" style={{ margin: "8px 0 0" }}>
                    These marks belong to the rating bodies; BadgARR is not affiliated with them and uses them only to identify a rating. Marks from{" "}
                    <a href={AGE_KIT_URL} target="_blank" rel="noopener">age-rating-kit</a> (MIT for its code; the marks keep the licence of their
                    Wikimedia Commons files). From Wikimedia Commons, public domain unless credited below:{" "}
                    {fromCommons.map((b, i) => (
                      <span key={b.id}>
                        {i ? (i === fromCommons.length - 1 ? " and " : ", ") : ""}
                        <a href={b.from} target="_blank" rel="noopener">{b.country}</a>
                      </span>
                    ))}
                    .{AGE_CREDITS.length ? " Credits: " + AGE_CREDITS.join("; ") + "." : ""}
                    {AGE_BOARDS.filter((b) => b.credit).map((b) => " " + b.country + ": " + b.credit + ".")}
                  </p>
                </div>
                <div className="ri-size" style={{ marginBottom: 10 }}>
                  <span style={{ minWidth: 124 }} title="The year, age rating, runtime, seasons and episodes badges on Silo's chip line. 1.00x is as tall as Silo's own chips.">Year, rating, time</span>
                  <input type="range" min={0.8} max={2} step={0.05} value={chipSize} onChange={(e) => change({ chipSize: +e.target.value })} aria-label="Year, rating and runtime badge size" />
                  <b>{chipSize.toFixed(2)}x</b>
                </div>
                <div className="ri-size" style={{ marginBottom: 14 }}>
                  <span style={{ minWidth: 124 }} title="The badge row above the ratings (4K, Atmos, 5.1...). 1.00x is as tall as Silo's own chips.">Badge row</span>
                  <input type="range" min={0.8} max={2} step={0.05} value={badgeSize} onChange={(e) => change({ badgeSize: +e.target.value })} aria-label="Badge row size" />
                  <b>{badgeSize.toFixed(2)}x</b>
                </div>
                <div className="ri-look" style={{ marginBottom: 6 }}>
                  <span title="Turned on, the badge is off on Silo's posters and shows only in the badge row above the ratings, with the image your profile gives its value.">
                    Title pages only
                  </span>
                  <div className="seg" role="group" aria-label="Badges on title pages only">
                    {(["studio", "network"] as const).map((b) => {
                      const on = pageOnly.includes(b);
                      return (
                        <button key={b} className={on ? "on" : ""} aria-pressed={on} onClick={() => change({ pageOnly: on ? pageOnly.filter((x) => x !== b) : [...pageOnly, b] })}>
                          {b === "studio" ? "Studio" : "Network"}
                        </button>
                      );
                    })}
                  </div>
                </div>
                <p className="muted small" style={{ margin: "0 0 14px" }}>
                  {pageOnly.length
                    ? `${pageOnly.map((b) => (b === "studio" ? "Studio" : "Network")).join(" and ")} ${pageOnly.length === 1 ? "is" : "are"} off on Silo's posters, so Silo shows no text for a value without an image. ${pageOnly.length === 1 ? "It shows" : "They show"} only in the badge row of the web player's title pages, with the logo your profile gives the title's value (nothing without one); Silo's TV and phone apps don't show ${pageOnly.length === 1 ? "it" : "them"}.`
                    : "Pick Studio or Network to turn it off on Silo's posters (no text for a value without an image) and show it only in the badge row of the web player's title pages, with the logo your profile gives the value."}
                </p>
              </>
            )}
            <div className="ri-preview">
              <div className="ri-rows">
                {SAMPLES.map((t, i) => {
                  // The title page badges, on the first title, at the size chosen.
                  const top = i === 0 && titleBadges ? <TitleBadgesPreview size={badgeSize} chipSize={chipSize} imgs={titleImgs} mark={ageSampleMark(board)} /> : null;
                  return look === "reception" ? <ReceptionPreview key={t.title} ri={ri} dir={dir} sample={t} top={top} /> : <PreviewRow key={t.title} ri={ri} dir={dir} sample={t} top={top} />;
                })}
                <p className="muted small" style={{ margin: 0 }}>
                  {look === "reception"
                    ? "Like MDBList's Reception: each score with its scale and the votes behind it, in place of Silo's row. Overall icon size sets its size; the icons need Silo Rating Icons."
                    : "The web player's title pages, with Silo Rating Icons and this add-on."}
                  {titleBadges &&
                    " Title page badges: the year and runtime with a calendar and a clock, the age rating's official mark, and above the ratings your profile's badge images for the title (4K, DV, Atmos, its studio...), the ones your posters use. Silo's 2160P-style chips step aside for them. 1.00x is as tall as Silo's chips."}
                </p>
              </div>
              <div className="ri-poster">
                <Poster width={170} title={SAMPLES[0].title} badges={posterBadges} />
                <span className="muted small">{ri.posters ? "Silo's posters, every app" : "Posters: left as Silo has them"}</span>
              </div>
            </div>
          </section>

          <section className="panel">
            <div className="phd"><h2>Ratings</h2></div>
            <div className="ri-size">
              <span>Overall icon size</span>
              <input type="range" min={0.8} max={3} step={0.05} value={ri.scale} onChange={(e) => change({ scale: +e.target.value })} aria-label="Overall icon size" />
              <b>{ri.scale.toFixed(2)}x</b>
            </div>
            <div className="ri-table">
              {SOURCES.map((s) => {
                const mode = modeOf(ri, s.id);
                const icon = mode === "hide" || mode === "text" ? null : (s.local ? "" : dir) + (mode === "logo" ? s.logo : s.alt);
                const k = scaleOf(ri, s.id, mode);
                return (
                  <div className="ri-src" key={s.id}>
                    <div className="ri-name">
                      <span className="ri-thumb">{icon ? <img src={icon} alt="" /> : <span className="ri-mark">{mode === "text" ? s.mark : "—"}</span>}</span>
                      <span>
                        <b>{s.name}</b>
                        <span className={"ri-where" + (s.badge ? " both" : "")}>{s.badge ? "Posters + web player" : "Web player"}</span>
                      </span>
                    </div>
                    <div className="seg" role="group" aria-label={s.name + " icon"}>
                      {MODES.map(([m, label]) => (
                        <button key={m} className={mode === m ? "on" : ""} aria-pressed={mode === m} onClick={() => setMode(s.id, m)}>{label}</button>
                      ))}
                    </div>
                    <div className={"ri-k" + (icon ? "" : " off")}>
                      <input type="range" min={0.3} max={3} step={0.05} value={k} disabled={!icon} onChange={(e) => setScale(scaleKey(s.id, mode), +e.target.value)} aria-label={s.name + " size"} />
                      <span>{k.toFixed(2)}x</span>
                    </div>
                  </div>
                );
              })}
            </div>
            <p className="muted small" style={{ margin: "10px 0 0" }}>
              Sizes are for the web player, as a share of the overall size. On posters Silo draws each logo at its badge size, which your profile sets. Metacritic,
              Letterboxd, Trakt and Roger Ebert come from BadgARR's extra ratings (see <b>Extra ratings</b>) or the{" "}
              <a href={EXTRA_RATINGS} target="_blank" rel="noopener">Extra Ratings</a> plug-in in Silo.
            </p>
          </section>

          <section className="panel">
            <div className="phd"><h2>Badges</h2><span className="tag">Web player</span></div>
            <p className="muted small" style={{ margin: "0 0 10px" }}>
              Silo doesn't know review counts or whether a site certified a title, so these show from a score only: close to the real rules, not the same.
            </p>
            <div className="ri-badges">
              <BadgeRow label="Certified Fresh" sub="Rotten Tomatoes critics at or above" on={ri.certifiedFresh} at={ri.certifiedFreshAt} unit="%" img={dir + "rt_certified.svg"}
                onToggle={(v) => change({ certifiedFresh: v })} onAt={(v) => change({ certifiedFreshAt: v })} />
              <BadgeRow label="Verified Hot" sub="Rotten Tomatoes audience at or above" on={ri.verifiedHot} at={ri.verifiedHotAt} unit="%" img={dir + "rt_verified_hot.svg"}
                onToggle={(v) => change({ verifiedHot: v })} onAt={(v) => change({ verifiedHotAt: v })} />
              <BadgeRow label="Metacritic Must-See" sub="Metascore at or above (Must-Watch for TV)" on={ri.mustSee} at={ri.mustSeeAt} unit="" img={dir + "metacritic_must_see.png"}
                onToggle={(v) => change({ mustSee: v })} onAt={(v) => change({ mustSeeAt: v })} />
              <div className="ri-badge">
                <label className="toggle"><input type="checkbox" checked={ri.top250} onChange={(e) => change({ top250: e.target.checked })} /> <b>IMDb Top 250</b></label>
                <span className="muted small">Rank beside the IMDb rating, from IMDb's charts, refreshed daily</span>
                <div className="ri-badge-ctl">
                  <div className="seg" role="group" aria-label="Top 250 look">
                    <button className={ri.top250Style === "icon" ? "on" : ""} onClick={() => change({ top250Style: "icon" })}>Top 250 #N</button>
                    <button className={ri.top250Style === "badge" ? "on" : ""} onClick={() => change({ top250Style: "badge" })}>#N</button>
                  </div>
                  <div className="ri-k">
                    <input type="range" min={0.3} max={3} step={0.05} value={ri.scales.top250 || 1} onChange={(e) => setScale("top250", +e.target.value)} aria-label="Top 250 size" />
                    <span>{(ri.scales.top250 || 1).toFixed(2)}x</span>
                  </div>
                </div>
              </div>
            </div>
          </section>
        </div>

        <aside className="sidecol">
          <ExtraRatings scores={state.scores} />
          <section className="panel">
            <div className="phd"><h2>Silo's posters</h2><span className="tag hl">Every app</span></div>
            <label className="toggle" style={{ marginBottom: 10 }}>
              <input type="checkbox" checked={ri.posters} onChange={(e) => change({ posters: e.target.checked })} /> Set Silo's poster rating badges
            </label>
            <p className="muted small" style={{ margin: "0 0 10px" }}>
              {ri.posters ? "Each rating's icon choice above goes on Silo's posters; Hidden turns its badge off." : "Off: Silo keeps its poster rating badges as they are."}
            </p>
            <div className={"stack" + (ri.posters ? "" : " ri-dim")}>
              {SOURCES.filter((s) => s.badge).map((s) => (
                <label key={s.id} className="ri-pos">
                  <span>{s.name}</span>
                  <select className="field" disabled={!ri.posters} value={ri.positions[s.badge!] || kit.ratings.find((b) => b.id === s.badge)?.defaultPosition}
                    onChange={(e) => setPos(s.badge!, e.target.value)}>
                    {kit.positions.map((p) => <option key={p.id} value={p.id}>{p.label}</option>)}
                  </select>
                </label>
              ))}
            </div>
          </section>
          <section className="panel">
            <div className="phd"><h2>Silo's web player</h2></div>
            {state.proxy && (
              <div className="ri-proxy">
                <b>No installs: open Silo through BadgARR</b>
                <a href={state.proxy} target="_blank" rel="noopener">{state.proxy}</a>
                <span className="muted small">
                  {state.proxyMine ? "Shows these rating icons" : "Shows the rating icons an admin saved"} in any browser. Sign-in and video go straight
                  through to Silo. On this address, leave Silo Rating Icons off in Tampermonkey, or the icons show twice.
                </span>
              </div>
            )}
            {state.proxy && <p className="muted small" style={{ margin: "12px 0 0" }}>Or, on Silo's own address, in each browser:</p>}
            <ol className="steps">
              <li>
                Install <b>Tampermonkey</b> (or Violentmonkey) in your browser, then{" "}
                <a href={USERSCRIPT} target="_blank" rel="noopener">install Silo Rating Icons</a>.
              </li>
              <li>
                {state.addon ? (
                  <>
                    <a href={state.addon} target="_blank" rel="noopener">Install BadgARR's add-on</a>: it loads these settings into Silo Rating Icons and
                    picks up each change you save here.
                  </>
                ) : (
                  <>Save this page, then install BadgARR's add-on from here.</>
                )}
              </li>
              <li>Reload Silo.</li>
            </ol>
            <label className="ri-sites">
              <span className="small">Silo's address for the add-on (optional)</span>
              <input className="field" type="text" inputMode="url" autoCapitalize="none" spellCheck={false} placeholder="https://silo.example.com"
                value={sites} aria-label="Silo's address for the add-on"
                onChange={(e) => {
                  setSites(e.target.value);
                  change({ addonSites: e.target.value.split(/[\s,]+/).filter(Boolean) });
                }} />
              <span className="muted small">
                The add-on then runs only there, not on every website you open. Several addresses: separate them with commas. Save, and Tampermonkey picks it up with its next update check.
              </span>
            </label>
            {state.addon && (
              <div className="pbtns">
                <button className="btn sm" onClick={() => void copyText(state.addon!, toast, "Add-on address copied.")}><Icon name="copy" />Copy address</button>
                <button className="btn ghost sm" onClick={() => void newLink()}>New address</button>
              </div>
            )}
            <p className="muted small" style={{ margin: "10px 0 0" }}>
              Works in browsers only: Silo's Android, Apple and Roku apps show the poster badges. Changes made in Silo Rating Icons' own panel stay until you save here again.
            </p>
          </section>
        </aside>
      </div>
    </>
  );
}

/** iconPosterBadges are Silo's poster rating badges as the rating icons set
 * them, for a poster preview; score gives each badge's score. */
export function iconPosterBadges(ri: RatingIcons, dir: string, kit: Kit, score: (badge: string) => string | undefined): PosterBadge[] {
  const out: PosterBadge[] = [];
  if (!ri.posters) return out;
  for (const s of SOURCES.filter((x) => x.badge)) {
    const mode = modeOf(ri, s.id);
    if (mode === "hide") continue;
    const pos = ri.positions?.[s.badge!] || kit.ratings.find((b) => b.id === s.badge)?.defaultPosition || "left-edge";
    out.push(mode === "text"
      ? { key: s.badge!, text: s.mark, score: score(s.badge!), position: pos, rating: true }
      : { key: s.badge!, image: dir + (mode === "logo" ? s.logo : s.alt), text: s.name, score: score(s.badge!), position: pos, rating: true });
  }
  return out;
}

/** withMaps gives every map a value, so the page never reads a missing one. */
const withMaps = (i: RatingIcons): RatingIcons => ({ ...i, modes: i.modes || {}, scales: i.scales || {}, positions: i.positions || {}, drawn: i.drawn || {} });

function posterPrefix(id: string) {
  return { imdb: "IMDb", tmdb: "TMDB", rt_critic: "RT", rt_audience: "Popcorn" }[id] || id;
}

function BadgeRow({ label, sub, on, at, unit, img, onToggle, onAt }: {
  label: string; sub: string; on: boolean; at: number; unit: string; img: string; onToggle: (v: boolean) => void; onAt: (v: number) => void;
}) {
  return (
    <div className="ri-badge">
      <label className="toggle"><input type="checkbox" checked={on} onChange={(e) => onToggle(e.target.checked)} /> <b>{label}</b></label>
      <span className="muted small">{sub}</span>
      <div className="ri-badge-ctl">
        <img className="ri-bimg" src={img} alt="" />
        <input className="field ri-at" type="number" min={0} max={100} value={at} disabled={!on} aria-label={label + " score"}
          onChange={(e) => onAt(Math.max(0, Math.min(100, Math.round(+e.target.value || 0))))} />
        <span className="muted small">{unit}</span>
      </div>
    </div>
  );
}

function PreviewRow({ ri, dir, sample, top }: { ri: RatingIcons; dir: string; sample: (typeof SAMPLES)[number]; top?: React.ReactNode }) {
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

function votesText(n: number) {
  const short = (v: number) => v.toFixed(1).replace(/\.0$/, "");
  if (n >= 1e6) return short(n / 1e6) + "M votes";
  if (n >= 1e3) return short(n / 1e3) + "K votes";
  return `${n} ${n === 1 ? "vote" : "votes"}`;
}

/** ReceptionPreview is a title page with the Reception look (webplayer/reception.js draws the real one). */
function ReceptionPreview({ ri, dir, sample, top }: { ri: RatingIcons; dir: string; sample: (typeof SAMPLES)[number]; top?: React.ReactNode }) {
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

/** ExtraRatings says whether this BadgARR looks up IMDb, Rotten Tomatoes, Metacritic, Letterboxd, Trakt and Roger Ebert scores. */
function ExtraRatings({ scores }: { scores?: RatingIconsState["scores"] }) {
  const on = !!scores?.on;
  const mine = on && !!scores?.mine;
  return (
    <section className="panel">
      <div className="phd">
        <h2>Extra ratings</h2>
        <span className={"tag" + (mine ? " hl" : "")}>{!on ? "Off" : mine ? "On" : "Admins only"}</span>
      </div>
      {!on ? (
        <p className="muted small" style={{ margin: 0 }}>
          IMDb, Rotten Tomatoes, Metacritic, Letterboxd, Trakt and Roger Ebert scores for your Silo servers, looked up through MDBList. Off on this BadgARR: its owner turns them on with
          a free MDBList API key in <code>MDBLIST_API_KEY</code> on BadgARR's Docker container.
        </p>
      ) : mine ? (
        <>
          <p className="muted small" style={{ margin: "0 0 8px" }}>
            On: the BadgARR plug-in gives your Silo servers IMDb, Rotten Tomatoes, Metacritic, Letterboxd, Trakt and Roger Ebert scores.{" "}
            {scores?.trakt ? "Trakt's come from Trakt itself." : <>Trakt's come from MDBList's copy; set <code>TRAKT_CLIENT_ID</code> for Trakt's own.</>}
          </p>
          {scores?.traktProblem && <div className="msg bad" style={{ margin: "0 0 8px" }}>Trakt: {scores.traktProblem}. Trakt's scores fall back to MDBList's copy until it answers.</div>}
          <ol className="steps">
            <li>Update the BadgARR plug-in in Silo.</li>
            <li>
              Check that each library asks it: in Silo, <b>Admin › Libraries</b>, a library's <b>Edit › Metadata › Provider Priority</b> lists <b>ratings</b>,
              ticked. Silo adds it when the plug-in is installed or updated by hand, not when it updates itself; if it is missing, install the plug-in again.
            </li>
            <li>In Silo, open <b>Admin › Settings › Library &amp; Metadata</b> and, under <b>Ratings</b>, tick Rotten Tomatoes (critics and audience), Metacritic, Letterboxd, Trakt and Roger Ebert. IMDb always shows.</li>
            <li>Run Silo's <b>Bulk Metadata Enrichment</b> task (Admin › Scheduled Tasks), or wait for its hourly run.</li>
            <li>
              Titles Silo already has scores for are not asked again by that task, so a source added later (such as Trakt's own after{" "}
              <code>TRAKT_CLIENT_ID</code> is set) reaches them only when Silo asks again. The Logs page notes each time Silo asks.
            </li>
          </ol>
          <RatingsCheck />
          <p className="muted small" style={{ margin: "8px 0 0" }}>Have the Extra Ratings plug-in too? Keep one of them on, so the scores aren't looked up twice.</p>
        </>
      ) : (
        <p className="muted small" style={{ margin: 0 }}>
          On for the Silo servers of this BadgARR's admins only: MDBList's free key is for personal use.
        </p>
      )}
    </section>
  );
}

type CheckScore = { score: number; votes?: number };
type CheckPart = { asked: boolean; error?: string; sources?: Record<string, CheckScore>; kept?: Record<string, CheckScore>; keptAt?: string };
type CheckResult = { kind: string; provider: string; id: string; mdblist: CheckPart; trakt: CheckPart; silo: Record<string, CheckScore> };

const CHECK_SOURCES: [string, string][] = [
  ["trakt", "Trakt"], ["imdb", "IMDb"], ["rt_critic", "RT critics"], ["rt_audience", "RT audience"],
  ["metacritic", "Metacritic"], ["letterboxd", "Letterboxd"], ["rogerebert", "Roger Ebert"],
];

const checkVotes = (n?: number) => (n ? " · " + votesText(n) : "");

/** RatingsCheck asks MDBList and Trakt afresh about one title (admins), and
 * shows each one's answer next to what BadgARR kept and now gives Silo. */
function RatingsCheck() {
  const [kind, setKind] = useState<"movie" | "show">("movie");
  const [id, setId] = useState("");
  const [busy, setBusy] = useState(false);
  const [res, setRes] = useState<CheckResult | null>(null);
  const [err, setErr] = useState("");
  const run = async () => {
    setBusy(true);
    setErr("");
    try {
      setRes(await api.post<CheckResult>("/api/rating-icons/check", { kind, id: id.trim() }));
    } catch (e) {
      setRes(null);
      setErr(errText(e));
    } finally {
      setBusy(false);
    }
  };
  const cell = (part: CheckPart | null, src: string, from: "sources" | "kept" = "sources") => {
    if (!part) return "";
    const map = part[from];
    if (from === "sources" && !part.asked) return "not asked";
    if (from === "sources" && part.error) return "failed";
    if (!map) return "—";
    const s = map[src];
    return s ? `${Math.round(s.score)}/100${checkVotes(s.votes)}` : "no score";
  };
  const when = (at?: string) => (at ? new Date(at).toLocaleString() : "");
  return (
    <div className="ri-check">
      <b>Check a title</b>
      <p className="muted small" style={{ margin: "2px 0 8px" }}>
        Asks MDBList and Trakt about one title now, and shows what each answers and what BadgARR gives Silo for it. The new answers replace the kept ones, so
        Silo gets them the next time it asks.
      </p>
      <form
        className="ri-check-form"
        onSubmit={(e) => {
          e.preventDefault();
          void run();
        }}
      >
        <select className="field" value={kind} onChange={(e) => setKind(e.target.value as "movie" | "show")} aria-label="Movie or show">
          <option value="movie">Movie</option>
          <option value="show">Show</option>
        </select>
        <input className="field" value={id} onChange={(e) => setId(e.target.value)} placeholder="IMDb ID (tt0319343) or TMDB ID" aria-label="IMDb or TMDB ID" />
        <button className="btn sm" type="submit" disabled={busy || !id.trim()}>{busy ? "Checking…" : "Check"}</button>
      </form>
      {err && <div className="msg bad" style={{ marginTop: 8 }}>{err}</div>}
      {res && (
        <div className="ri-check-res">
          <table>
            <thead>
              <tr><th></th><th>MDBList</th><th>Trakt</th><th>Silo gets</th></tr>
            </thead>
            <tbody>
              {CHECK_SOURCES.map(([src, name]) => (
                <tr key={src}>
                  <th>{name}</th>
                  <td>{cell(res.mdblist, src)}</td>
                  <td>{src === "trakt" ? cell(res.trakt, src) : ""}</td>
                  <td>{res.silo[src] ? `${Math.round(res.silo[src].score)}/100${checkVotes(res.silo[src].votes)}` : "nothing"}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {res.mdblist.error && <div className="msg bad" style={{ marginTop: 8 }}>MDBList: {res.mdblist.error}</div>}
          {res.trakt.error && <div className={"msg" + (res.trakt.asked ? " bad" : "")} style={{ marginTop: 8 }}>Trakt: {res.trakt.error}</div>}
          <p className="muted small" style={{ margin: "8px 0 0" }}>
            Looked up by {res.provider === "imdb" ? "IMDb" : "TMDB"} ID {res.id}.
            {res.mdblist.keptAt && ` Before this check BadgARR had MDBList's answer from ${when(res.mdblist.keptAt)} (Trakt: ${cell(res.mdblist, "trakt", "kept")}).`}
            {res.trakt.keptAt && ` Trakt's from ${when(res.trakt.keptAt)}: ${cell(res.trakt, "trakt", "kept")}.`}
            {!res.mdblist.keptAt && !res.trakt.keptAt && " BadgARR had kept no answer for it: Silo has not asked about it in the last 7 days."}
          </p>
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

/** The badges the title page preview shows: the age rating, then a row like
 * the web player's, from the profile of the user's first Silo server (or
 * their first profile). */
type TitleImages = { row: Assignment[]; look: Look | null };

// Values a 4K movie's row would show, badge by badge (the first that the
// profile has an image for).
const PREVIEW_ROW: [string, RegExp][][] = [
  [["resolution_hdr_audio", /^2160p/i], ["resolution_hdr", /^2160p/i], ["resolution", /^2160p$/i], ["resolution", /./]],
  [["audio", /atmos/i], ["audio", /./]],
  [["audio_channels", /^5\.1$/], ["audio_channels", /./]],
  [["video_codec", /hevc|h\.?265/i], ["video_codec", /./]],
  [["container", /^mkv$/i], ["container", /./]],
];

function useTitleImages(): TitleImages | null {
  const [imgs, setImgs] = useState<TitleImages | null>(null);
  useEffect(() => {
    let gone = false;
    (async () => {
      const { servers } = await api.get<{ servers: Server[] }>("/api/servers");
      let id = servers.find((s) => s.profileId)?.profileId;
      if (!id) id = (await api.get<{ profiles: ProfileSummary[] }>("/api/profiles")).profiles[0]?.id;
      if (!id) return;
      const p = await api.get<Profile>("/api/profiles/" + id);
      const as = p.data.assignments || [];
      const pick = (badge: string, want: RegExp) => as.find((a) => a.target.startsWith(badge + "|") && want.test(a.target.slice(badge.length + 1)));
      const row: Assignment[] = [];
      for (const choices of PREVIEW_ROW) {
        const a = choices.map(([b, w]) => pick(b, w)).find(Boolean);
        // A combined badge stands for the resolution, HDR and audio, as in the web player.
        if (a && !(row.length && /^resolution_hdr_audio\|/.test(row[0].target) && a.target.startsWith("audio|"))) row.push(a);
      }
      if (!gone) setImgs({ row, look: p.data.look || null });
    })().catch(() => {
      /* drawn samples instead */
    });
    return () => {
      gone = true;
    };
  }, []);
  return imgs;
}

const CalIcon = () => (
  <svg viewBox="0 0 24 24" aria-hidden="true"><rect x="3.5" y="5" width="17" height="15.5" rx="2.5" /><path d="M3.5 10h17M8 3v4M16 3v4" /></svg>
);
const ClockIcon = () => (
  <svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="8.5" /><path d="M12 7.5V12l3 2" /></svg>
);

/** TitleBadgesPreview is the title page badges as the web player draws
 * them (webplayer.js): Silo's chips are about 26px tall at 1x. */
function TitleBadgesPreview({ size, chipSize, imgs, mark }: { size: number; chipSize: number; imgs: TitleImages | null; mark?: AgeMarkPic }) {
  useArtRedraw();
  const img = (a: Assignment) => <img key={a.target} src={artSrc(a, imgs?.look)} onError={fallback(a.imageData || a.imageURL)} alt={a.name} title={a.name} />;
  return (
    <div className="tb" style={{ "--bgr-h": Math.round(26 * size) + "px", "--bgr-ch": Math.round(26 * chipSize) + "px" } as React.CSSProperties}>
      <div className="tb-line tb-chips">
        <span className="tb-chip"><CalIcon />2025</span>
        {mark ? <img src={mark.src} alt={mark.label} title={mark.title} style={ageMarkStyle(mark, "var(--bgr-h)")} /> : <span className="tb-chip">PG-13</span>}
        <span className="tb-chip"><ClockIcon />2H 4M</span>
      </div>
      <div className="tb-line">
        {imgs?.row.length ? imgs.row.map(img) : ["4K", "Atmos", "5.1", "HEVC", "MKV"].map((t) => <span className="tb-chip" key={t}>{t}</span>)}
      </div>
    </div>
  );
}
