import { useEffect, useRef, useState } from "react";
import { errText } from "../../shared/api";
import { modeOf } from "../../shared/player";
import type { RatingIcons, RatingIconsState } from "../types";

// Badges and scores on title pages in Silo's own apps: BadgARR's Silo proxy
// draws them below the title's logo (applogo.go). The list is appbadges.go's.

type AppBadge = { id: string; name: string; hint?: string };

const FACTS: AppBadge[] = [
  { id: "year", name: "Year", hint: "A series shows its first and last year" },
  { id: "age", name: "Age rating", hint: "The official mark" },
  { id: "episodes", name: "Episodes", hint: "Series only" },
  { id: "resolution", name: "Resolution" },
  { id: "hdr", name: "HDR" },
  { id: "audio", name: "Audio" },
  { id: "audio_channels", name: "Audio channels" },
  { id: "video_codec", name: "Video codec" },
  { id: "container", name: "Container" },
  { id: "release_type", name: "Release type" },
  { id: "edition", name: "Edition" },
  { id: "studio", name: "Studio or network", hint: "A film's studio, a series' network" },
];
const SCORES: AppBadge[] = [
  { id: "imdb", name: "IMDb" },
  { id: "tmdb", name: "TMDB" },
  { id: "rt_critic", name: "Rotten Tomatoes critics" },
  { id: "rt_audience", name: "Rotten Tomatoes audience" },
  { id: "metacritic", name: "Metacritic" },
  { id: "letterboxd", name: "Letterboxd" },
  { id: "trakt", name: "Trakt" },
  { id: "rogerebert", name: "Roger Ebert" },
  { id: "tvdb", name: "TVDB" },
];
const RANKS: AppBadge[] = [
  { id: "popular", name: "IMDb popularity" },
  { id: "streaming", name: "JustWatch streaming" },
  { id: "voted", name: "MDBList most voted" },
];

type Screen = "phone" | "mac" | "tv";
type Props = { ri: RatingIcons; state: RatingIconsState; change: (patch: Partial<RatingIcons>) => void };

export function AppBadges({ ri, state, change }: Props) {
  const [screen, setScreen] = useState<Screen>("phone");
  const [series, setSeries] = useState(false);
  const chosen = ri.appBadges || [];
  const toggle = (id: string) => change({ appBadges: chosen.includes(id) ? chosen.filter((b) => b !== id) : [...chosen, id] });
  const list = (label: string, all: AppBadge[]) => (
    <div className="ab-group">
      <span className="muted small">{label}</span>
      <div className="pills" role="group" aria-label={label}>
        {all.map((b) => {
          // Hidden under Ratings is hidden here too.
          const hidden = modeOf(ri, b.id === "popular" ? "imdb" : b.id) === "hide";
          const on = chosen.includes(b.id) && !hidden;
          return (
            <button key={b.id} className={"pill" + (on ? " on" : "")} aria-pressed={on} disabled={hidden} title={hidden ? "Hidden under Ratings below" : b.hint} onClick={() => toggle(b.id)}>
              {b.name}
            </button>
          );
        })}
      </div>
    </div>
  );
  return (
    <section className="panel">
      <div className="phd"><h2>Silo's apps</h2><span className={"tag" + (ri.app && state.proxy ? " hl" : "")}>{ri.app ? "On" : "Off"}</span></div>
      <label className="toggle" style={{ marginBottom: 10 }}>
        <input type="checkbox" checked={!!ri.app} onChange={(e) => change({ app: e.target.checked })} /> Show badges and scores on title pages in Silo's apps
      </label>
      <p className="muted small" style={{ margin: "0 0 12px" }}>
        For Silo's iPhone, iPad, Mac, Android, Apple TV, Android TV and Roku apps. BadgARR draws them below the title's logo and hands the app that picture;
        nothing in Silo changes. A title without a logo gets its name in type instead; in Japanese, Korean and other non-Latin letters it keeps Silo's own text.{" "}
        {!state.proxy ? (
          <b>This needs BadgARR's Silo address, which isn't set up: an admin adds Silo's address under <a href="#/settings/connections">Settings › Connections</a>.</b>
        ) : (
          <>
            In the app, connect to <b>{state.proxy}</b> as the server; on Silo's own address nothing changes.
            {!state.proxyMine && " That address shows what an admin saved, not your choices here."}
          </>
        )}
      </p>
      {ri.app && (
        <>
          <div className="ri-look">
            <div className="seg" role="group" aria-label="Preview screen">
              <button className={screen === "phone" ? "on" : ""} aria-pressed={screen === "phone"} onClick={() => setScreen("phone")}>Phone</button>
              <button className={screen === "mac" ? "on" : ""} aria-pressed={screen === "mac"} onClick={() => setScreen("mac")}>Mac</button>
              <button className={screen === "tv" ? "on" : ""} aria-pressed={screen === "tv"} onClick={() => setScreen("tv")}>TV</button>
            </div>
            <div className="seg" role="group" aria-label="Preview title">
              <button className={!series ? "on" : ""} aria-pressed={!series} onClick={() => setSeries(false)}>Movie</button>
              <button className={series ? "on" : ""} aria-pressed={series} onClick={() => setSeries(true)}>Series</button>
            </div>
          </div>
          <Preview ri={ri} screen={screen} series={series} />
          {list("Facts", FACTS)}
          {list("Scores", SCORES)}
          {list("Charts", RANKS)}
          <p className="muted small" style={{ margin: "12px 0 0" }}>
            The first row has the facts, the second the first five scores, the third the other scores and the charts. A Mac and a TV show the first two rows. When
            the logo is tall, a phone shows the first two rows as well, and a Mac and a TV have the badges at its side, in up to four shorter rows (three on a
            Mac). What doesn't fit is left out. Resolution to Studio or network use your profile's badge images: a value without an image shows nothing. The apps
            don't tell BadgARR which version you pick, so a title with several shows each resolution, and HDR, audio and the like only when all versions have the
            same. Icons follow <b>Ratings</b> below.
          </p>
        </>
      )}
    </section>
  );
}

/** Preview is a made-up title drawn by BadgARR just as for the app. */
function Preview({ ri, screen, series }: { ri: RatingIcons; screen: Screen; series: boolean }) {
  const [src, setSrc] = useState("");
  const [err, setErr] = useState("");
  const shown = useRef("");
  // The posters' drawn logos are large and not part of it.
  const body = JSON.stringify({ icons: { ...ri, drawn: {} }, screen, series });
  useEffect(() => {
    const stop = new AbortController();
    const timer = setTimeout(async () => {
      try {
        const res = await fetch("/api/rating-icons/app-preview", {
          method: "POST", credentials: "same-origin", signal: stop.signal, headers: { "Content-Type": "application/json", "X-Badgarr": "1" }, body,
        });
        if (!res.ok) throw new Error((await res.json().catch(() => null))?.error || "The preview could not be drawn.");
        const url = URL.createObjectURL(await res.blob());
        if (stop.signal.aborted) return URL.revokeObjectURL(url);
        URL.revokeObjectURL(shown.current);
        shown.current = url;
        setSrc(url);
        setErr("");
      } catch (e) {
        if (!stop.signal.aborted) setErr(errText(e));
      }
    }, 250);
    return () => {
      clearTimeout(timer);
      stop.abort();
    };
  }, [body]);
  useEffect(() => () => URL.revokeObjectURL(shown.current), []);
  return (
    <div className={"ab-screen " + screen}>
      {err ? <span className="small">{err}</span> : src ? <img src={src} alt={`A made-up ${series ? "series" : "movie"} as Silo's ${{ phone: "phone", mac: "Mac", tv: "TV" }[screen]} app shows it`} /> : <span className="small">Drawing…</span>}
    </div>
  );
}
