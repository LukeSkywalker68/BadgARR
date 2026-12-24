import { useEffect, useRef, useState } from "react";
import { errText } from "../../shared/api";
import { AppScreen, Stage, useWidth, type Layout } from "../../shared/Devices";
import { modeOf } from "../../shared/player";
import { APP_SAMPLES } from "../samplePreviews";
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
  const [screen, setScreen] = useState<"all" | Screen>("all");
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
          <div className="ri-look" style={{ marginBottom: 0 }}>
            <div className="seg" role="group" aria-label="Preview screen">
              {([["all", "All"], ["phone", "Phone"], ["mac", "Mac"], ["tv", "TV"]] as const).map(([id, name]) => (
                <button key={id} className={screen === id ? "on" : ""} aria-pressed={screen === id} onClick={() => setScreen(id)}>{name}</button>
              ))}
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

/** The devices of the preview; a chosen one is in front, the others dimmed behind it. */
const LAYOUTS: Record<"all" | Screen, Layout> = {
  all: { w: 858, h: 540, places: { tv: { x: 184, y: 30, w: 580 }, mac: { x: 456, y: 262, w: 364, at: "front" }, phone: { x: 40, y: 176, w: 168, at: "front" } } },
  phone: { w: 858, h: 540, places: { tv: { x: 34, y: 92, w: 400, at: "back" }, mac: { x: 520, y: 200, w: 330, at: "back" }, phone: { x: 307, y: 16, w: 244, at: "front" } } },
  mac: { w: 858, h: 540, places: { tv: { x: 16, y: 60, w: 380, at: "back" }, mac: { x: 82, y: 30, w: 694, at: "front" }, phone: { x: 734, y: 190, w: 140, at: "back" } } },
  tv: { w: 858, h: 540, places: { tv: { x: 58, y: 34, w: 742, at: "front" }, mac: { x: 10, y: 280, w: 300, at: "back" }, phone: { x: 730, y: 190, w: 140, at: "back" } } },
};
// The same on a phone's narrow page.
const SMALL: Record<"all" | Screen, Layout> = {
  all: { w: 360, h: 430, places: { tv: { x: 14, y: 16, w: 332 }, mac: { x: 128, y: 226, w: 218, at: "front" }, phone: { x: 22, y: 150, w: 122, at: "front" } } },
  phone: { w: 360, h: 430, places: { phone: { x: 82, y: 12, w: 196, at: "front" } } },
  mac: { w: 360, h: 430, places: { mac: { x: 14, y: 92, w: 332, at: "front" } } },
  tv: { w: 360, h: 430, places: { tv: { x: 8, y: 104, w: 344, at: "front" } } },
};
const SCREENS: Screen[] = ["tv", "mac", "phone"];

/** Preview is a made-up title on each device, its logo drawn by BadgARR just as for the app. */
function Preview({ ri, screen, series }: { ri: RatingIcons; screen: "all" | Screen; series: boolean }) {
  const [pics, setPics] = useState<Partial<Record<Screen, string>>>({});
  const [err, setErr] = useState("");
  const [box, width] = useWidth();
  const shown = useRef<string[]>([]);
  // The posters' drawn logos are large and not part of it.
  const icons = JSON.stringify({ ...ri, drawn: {} });
  useEffect(() => {
    const stop = new AbortController();
    const draw = async (screen: Screen) => {
      const res = await fetch("/api/rating-icons/app-preview", {
        method: "POST", credentials: "same-origin", signal: stop.signal, headers: { "Content-Type": "application/json", "X-Badgarr": "1" },
        body: `{"icons":${icons},"screen":"${screen}","series":${series}}`,
      });
      if (!res.ok) throw new Error((await res.json().catch(() => null))?.error || "The preview could not be drawn.");
      return URL.createObjectURL(await res.blob());
    };
    const timer = setTimeout(async () => {
      try {
        const urls = await Promise.all(SCREENS.map(draw));
        const old = stop.signal.aborted ? urls : shown.current;
        old.forEach((u) => URL.revokeObjectURL(u));
        if (stop.signal.aborted) return;
        shown.current = urls;
        setPics(Object.fromEntries(SCREENS.map((s, i) => [s, urls[i]])));
        setErr("");
      } catch (e) {
        if (!stop.signal.aborted) setErr(errText(e));
      }
    }, 250);
    return () => {
      clearTimeout(timer);
      stop.abort();
    };
  }, [icons, series]);
  useEffect(() => () => shown.current.forEach((u) => URL.revokeObjectURL(u)), []);
  const t = APP_SAMPLES[series ? "series" : "movie"];
  const on = { all: "a phone, a Mac and a TV", phone: "a phone", mac: "a Mac", tv: "a TV" }[screen];
  return (
    <div ref={box} style={{ margin: "12px 0 16px" }}>
      {err && <div className="msg bad" style={{ marginBottom: 8 }}>{err}</div>}
      {width > 0 && (
        <Stage layout={(width < 560 ? SMALL : LAYOUTS)[screen]} width={width} label={`${t.text.name}, a made-up ${series ? "series" : "film"}, in Silo's app on ${on}`}
          screens={Object.fromEntries(SCREENS.map((kind) => [kind, <AppScreen key={kind} kind={kind} art={t.art} picture={pics[kind]} text={t.text} />]))} />
      )}
    </div>
  );
}
