import { useCallback, useEffect, useRef, useState } from "react";
import { makeApi, errText } from "../shared/api";
import { ago, until } from "../shared/format";
import { Wordmark } from "../shared/Logo";
import { Icon } from "../shared/icons";
import { Poster, type PosterBadge } from "../shared/Poster";
import { PlayerPage, TitleBadges, type AgeMark, type PlayerTitle } from "../shared/player";
import type { RatingIcons } from "../site/types";
import type { Current, CurrentBadge, Job, Status } from "./types";

// Paths are relative: the page lives under /api/v2/plugin-content/plugins/<id>/.
const api = makeApi();

// Approval pages (Silo's /activate, BadgARR's pairing page) open in a small
// window this page closes once the approval went through. A blocked pop-up
// falls back to a new tab.
let approveWindow: Window | null = null;
function popupFeatures() {
  const w = Math.min(520, screen.availWidth), h = Math.min(760, screen.availHeight);
  const left = Math.max(0, Math.round((screen.availWidth - w) / 2)), top = Math.max(0, Math.round((screen.availHeight - h) / 3));
  return `popup=yes,width=${w},height=${h},left=${left},top=${top}`;
}
/** webUrl answers url when it is an http(s) address and throws otherwise:
 * this page runs in Silo's admin, so a javascript: or data: address must
 * never reach the approval window. */
function webUrl(url: string): string {
  let u: URL;
  try {
    u = new URL(url);
  } catch {
    throw new Error("The approval page's address is not a web address. Pair again, and check the BadgARR address.");
  }
  if (u.protocol !== "http:" && u.protocol !== "https:")
    throw new Error("The approval page's address is not a web page (http or https), so it was not opened. Check the BadgARR address.");
  return u.href;
}
/** disown cuts the approval window's link back to this page, so the page it
 * shows cannot navigate Silo's admin. The window keeps its name, so it is
 * still reused and closed from here. */
function disown(w: Window | null) {
  try {
    if (w) w.opener = null;
  } catch {
    /* already showing another site's page, disowned when it was opened */
  }
}
/** openApprove opens url in the approval window, right away (a click). */
function openApprove(url: string) {
  const href = webUrl(url);
  approveWindow = window.open(href, "badgarr-approve", popupFeatures());
  if (!approveWindow) window.open(href, "_blank", "noopener");
  else {
    disown(approveWindow);
    approveWindow.focus();
  }
}
/** preopenApprove opens the window during the click, before the address is
 * known: browsers block pop-ups opened after waiting for a server. */
function preopenApprove() {
  approveWindow = window.open("", "badgarr-approve", popupFeatures());
  disown(approveWindow);
  try {
    approveWindow?.document.write("<title>BadgARR</title><body style='background:#0e0d14;color:#8f8ba3;font:15px system-ui;display:grid;place-items:center;height:90vh'>Getting a code…</body>");
  } catch {
    /* not ours to write */
  }
}
/** sendApprove points the window opened by preopenApprove at url. */
function sendApprove(url: string) {
  const href = webUrl(url);
  if (approveWindow && !approveWindow.closed) {
    approveWindow.location.href = href;
    approveWindow.focus();
  } else openApprove(href);
}
function closeApprove() {
  try {
    approveWindow?.close();
  } catch {
    /* already gone */
  }
  approveWindow = null;
}

export function PluginApp() {
  const [status, setStatus] = useState<Status | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState("");
  const [note, setNote] = useState<{ text: string; bad?: boolean } | null>(null);

  // Status requests can overlap (a poll and the refresh after an action), and
  // an older one can answer last: it must not bring back an earlier state.
  // Every answer still counts while nothing newer has answered, so slow
  // answers never leave the page stuck.
  const started = useRef(0), shown = useRef(0);
  const refresh = useCallback(async () => {
    const mine = ++started.current;
    try {
      const st = await api.get<Status>("api/status");
      if (mine < shown.current) return;
      shown.current = mine;
      setStatus(st);
      setError("");
    } catch (e) {
      if (mine < shown.current) return;
      shown.current = mine;
      setError(errText(e));
    }
  }, []);

  // When an approval goes through, close its window and say so here.
  const prev = useRef<Status | null>(null);
  useEffect(() => {
    const p = prev.current;
    prev.current = status;
    if (!p || !status) return;
    if (!(p.silo.method && p.silo.ok) && status.silo.method && status.silo.ok) {
      closeApprove();
      setNote({ text: `Connected to Silo${status.silo.account ? ` as ${status.silo.account}` : ""}.${status.badgarr.linked ? "" : " Next: pair with BadgARR."}` });
    }
    if (!p.badgarr.linked && status.badgarr.linked) {
      closeApprove();
      setNote({ text: `Paired with BadgARR${status.badgarr.server ? ` as “${status.badgarr.server}”` : ""}. ${status.badgarr.profile ? `Applying “${status.badgarr.profile}”…` : "Pick a profile for this server on BadgARR."}` });
    }
  }, [status]);

  // Poll quickly while something is waiting or running.
  const waiting = !!status && (!!status.silo.connect?.state?.match(/pending|opened/) || status.badgarr.pair?.state === "pending" || status.badgarr.running);
  useEffect(() => {
    refresh();
    const t = window.setInterval(refresh, waiting ? 2500 : 30000);
    return () => window.clearInterval(t);
  }, [refresh, waiting]);

  const act = async (name: string, fn: () => Promise<unknown>, done?: string) => {
    setBusy(name);
    setNote(null);
    try {
      await fn();
      if (done) setNote({ text: done });
    } catch (e) {
      setNote({ text: errText(e), bad: true });
    }
    setBusy("");
    refresh();
  };

  return (
    <div className="pwrap">
      <header className="ptop">
        <div className="brand"><Wordmark size={34} /></div>
        <span className="pfor">for Silo</span>
        {status && <span className="pver">v{status.version}</span>}
        <a className="btn ghost sm" href="https://github.com/LukeSkywalker68/BadgARR#readme" target="_blank" rel="noopener"><Icon name="ext" />Help</a>
        <a className="btn ghost sm" href="licenses" target="_blank" rel="noopener">Licences</a>
      </header>
      <p className="pintro muted">
        Packs, profiles, badge size and rating badges are chosen on your BadgARR website. This page connects Silo to it and previews how your titles look.
      </p>
      {error && <div className="msg bad">{error}</div>}
      {note && <div className={"msg " + (note.bad ? "bad" : "ok")}>{note.text}</div>}
      {status && (
        <>
          <div className="pgrid">
            <SiloCard s={status} busy={busy} act={act} />
            <BadgarrCard s={status} busy={busy} act={act} />
          </div>
          <CurrentCard s={status} />
        </>
      )}
      {!status && !error && <p className="muted">Loading…</p>}
    </div>
  );
}

type Act = (name: string, fn: () => Promise<unknown>, done?: string) => Promise<void>;

function Step({ n, done, title, children, extra }: { n: number; done: boolean; title: string; children: React.ReactNode; extra?: React.ReactNode }) {
  return (
    <section className={"panel pstep" + (done ? " done" : "")}>
      <div className="phd">
        <h2><span className="pnum">{done ? <Icon name="check" /> : n}</span>{title}</h2>
        {extra}
      </div>
      {children}
    </section>
  );
}

function CodeBox({ code, expiresAt, opened, children }: { code: string; expiresAt: string; opened?: boolean; children?: React.ReactNode }) {
  return (
    <div className="pcode">
      <div className="paircode mono">{code}</div>
      <span className="muted small">
        {opened ? "Opened: press Approve there." : "Approve in the window that opened"} · it closes by itself · expires {until(expiresAt)}
      </span>
      <div className="pbtns">{children}</div>
    </div>
  );
}

function SiloCard({ s, busy, act }: { s: Status; busy: string; act: Act }) {
  const silo = s.silo;
  const c = silo.connect;
  const pending = !!c && (c.state === "pending" || c.state === "opened");
  const connected = !!silo.method && silo.ok;
  // act shows an address that cannot be opened; window.open still runs during the click.
  const openSilo = (path: string) => act("open", async () => openApprove(new URL(path, location.origin).toString()));
  const start = () => {
    preopenApprove();
    void act("connect", async () => {
      try {
        const r = await api.post<{ activatePath: string }>("api/silo/connect");
        sendApprove(new URL(r.activatePath, location.origin).toString());
      } catch (e) {
        closeApprove();
        throw e;
      }
    });
  };
  return (
    <Step n={1} done={connected} title="Connect to Silo"
      extra={silo.method ? <span className={"pill-s " + (silo.ok ? "ok" : "bad")}>{silo.ok ? "Connected" : "Problem"}</span> : <span className="pill-s wait">Not connected</span>}>
      {pending ? (
        <CodeBox code={c!.userCode} expiresAt={c!.expiresAt} opened={c!.state === "opened"}>
          <button className="btn primary" onClick={() => openSilo(c!.activatePath)}>Open Silo to approve</button>
          <button className="btn ghost" disabled={busy === "cancel"} onClick={() => act("cancel", () => api.post("api/silo/cancel"))}>Cancel</button>
        </CodeBox>
      ) : silo.method === "apikey" ? (
        <>
          {silo.ok && <div className="pok"><Icon name="check" />Connected to Silo with the Silo API key</div>}
          <p className="pline">Set once in this plug-in's settings (Admin › Plugins › BadgARR). Nothing else to do here.</p>
          {silo.message && <div className={"rmsg" + (silo.ok ? "" : " bad")}>{silo.message}</div>}
        </>
      ) : silo.method === "session" ? (
        <>
          {silo.ok && <div className="pok"><Icon name="check" />Connected to Silo{silo.account ? <> as <b>{silo.account}</b></> : null}</div>}
          <p className="pline">BadgARR uses this sign-in to upload badge images and save the Poster badges.</p>
          {silo.message && <div className={"rmsg" + (silo.ok ? "" : " bad")}>{silo.message}</div>}
          <div className="pbtns">
            {!silo.ok && <button className="btn primary" onClick={start} disabled={busy === "connect"}>Connect again</button>}
            <button className="btn ghost sm" disabled={busy === "disconnect"} onClick={() => confirm("Disconnect BadgARR from Silo? It stops changing badges until you connect again.") && act("disconnect", () => api.post("api/silo/disconnect"), "Disconnected from Silo.")}>Disconnect</button>
          </div>
        </>
      ) : (
        <>
          <p className="pline">BadgARR needs your permission to change Silo's poster badges. Press <b>Connect</b>, then <b>Approve</b> in the Silo tab that opens.</p>
          {c && c.state !== "pending" && <div className="rmsg bad">{c.message || (c.state === "denied" ? "The request was denied." : "The code expired before it was approved.")}</div>}
          {silo.message && !silo.message.startsWith("Not connected to Silo yet") && <div className="rmsg bad">{silo.message}</div>}
          <div className="pbtns">
            <button className="btn primary" onClick={start} disabled={busy === "connect"}>{busy === "connect" ? "Starting…" : "Connect to Silo"}</button>
          </div>
          <SetOnceHint />
        </>
      )}
    </Step>
  );
}

const URL_KEY = "badgarr.url";

/** webAddress answers s when it is an http(s) address, else "": only such an
 * address is kept in the browser for next time, or taken from it. */
function webAddress(s: string | null): string {
  return s && s.length <= 2000 && /^https?:\/\/[^\s/?#][^\s]*$/i.test(s) ? s : "";
}

/** SetOnceHint points at the settings: two keys there replace both steps. */
function SetOnceHint() {
  return (
    <p className="muted small" style={{ margin: "12px 0 0" }}>
      Or set it up once: paste a <b>BadgARR key</b> (BadgARR › Settings › Connections) and a <b>Silo API key</b> in this plug-in's settings, and the page never asks again.
    </p>
  );
}

function BadgarrCard({ s, busy, act }: { s: Status; busy: string; act: Act }) {
  const b = s.badgarr;
  const p = b.pair;
  const pending = !!p && p.state === "pending";
  const [url, setUrl] = useState(() => webAddress(localStorage.getItem(URL_KEY)));
  const job = useJob(b.running ? b.job : "");
  // Once BadgARR says its own address, a later pairing starts from that one,
  // not from the one typed at first (the host's IP address, say).
  useEffect(() => {
    const own = b.badgarrName ? webAddress(b.badgarrUrl || "") : "";
    if (!own) return;
    localStorage.setItem(URL_KEY, own);
    setUrl(own);
  }, [b.badgarrName, b.badgarrUrl]);
  const pair = (e: React.FormEvent) => {
    e.preventDefault();
    const typed = webAddress(url.trim());
    if (typed) localStorage.setItem(URL_KEY, typed);
    preopenApprove();
    void act("pair", async () => {
      try {
        const r = await api.post<{ verifyUrl: string }>("api/badgarr/pair", { url: url.trim() });
        sendApprove(r.verifyUrl);
      } catch (e) {
        closeApprove();
        throw e;
      }
    });
  };
  const head = b.linked ? (
    b.running ? <span className="pill-s wait">Syncing</span> : b.ok ? <span className="pill-s ok">Synced</span> : b.lastCheck ? <span className="pill-s bad">Problem</span> : <span className="pill-s wait">Checking</span>
  ) : (
    <span className="pill-s wait">Not paired</span>
  );
  return (
    <Step n={2} done={b.linked && b.ok} title="Pair with BadgARR" extra={head}>
      {pending ? (
        <CodeBox code={p!.userCode} expiresAt={p!.expiresAt}>
          <button className="btn primary" onClick={() => act("open", async () => openApprove(p!.verifyUrl))}>Open BadgARR to approve</button>
          <button className="btn ghost" disabled={busy === "pcancel"} onClick={() => act("pcancel", () => api.post("api/badgarr/pair/cancel"))}>Cancel</button>
        </CodeBox>
      ) : b.linked ? (
        <>
          {b.ok && <div className="pok"><Icon name="check" />{b.source === "settings" ? "Connected to BadgARR with the BadgARR key" : "Paired with BadgARR"}{b.badgarrName ? <> at <b>{b.badgarrName}</b></> : null}</div>}
          {b.warning && <div className="rmsg warn" role="alert">{b.warning}</div>}
          <div className="facts pfacts">
            <div className="stat"><b>{b.server || "—"}</b><span>server in BadgARR</span></div>
            <div className="stat"><b>{b.profile || "No profile"}</b><span>profile</span></div>
            <div className="stat"><b>{ago(b.lastCheck)}</b><span>last check{b.nextCheck && !b.running ? ` · next ${until(b.nextCheck)}` : ""}</span></div>
            <div className="stat"><b>{ago(b.lastApplied)}</b><span>last change applied</span></div>
          </div>
          {job && <JobBar job={job} />}
          {b.message && !job && <div className={"rmsg" + (b.ok ? "" : " bad")}>{b.message}</div>}
          <div className="pbtns">
            <button className="btn primary" disabled={b.running || busy === "sync"} onClick={() => act("sync", () => api.post("api/badgarr/sync"))}><Icon name="sync" />Sync now</button>
            {b.badgarrUrl && <a className="btn" href={b.badgarrUrl.replace(/\/$/, "") + "/#/servers"} target="_blank" rel="noopener"><Icon name="ext" />Open BadgARR</a>}
            {b.source === "paired" && (
              <button className="btn ghost sm" disabled={busy === "unlink"} onClick={() => confirm("Unpair from BadgARR? Silo keeps the badges it has but stops getting changes.") && act("unlink", () => api.post("api/badgarr/unlink"), "Unpaired from BadgARR.")}>Unpair</button>
            )}
          </div>
          {!b.badgarrName && b.ok && (
            <p className="muted small" style={{ margin: "12px 0 0" }}>To show and open BadgARR's own address here, set it on BadgARR under <b>Settings › Connections › BadgARR's address</b>.</p>
          )}
        </>
      ) : (
        <>
          <p className="pline">Enter your BadgARR website's address. BadgARR shows a code here; approve it on the website and pick the profile this server shows.</p>
          {p && <div className="rmsg bad">{p.message || (p.state === "denied" ? "The request was denied on BadgARR." : "The code expired before it was approved.")}</div>}
          <form className="pform" onSubmit={pair}>
            <input className="field" type="url" required placeholder="https://badgarr.example.com" value={url} onChange={(e) => setUrl(e.target.value)} aria-label="BadgARR address" />
            <button className="btn primary" type="submit" disabled={busy === "pair"}>{busy === "pair" ? "Asking…" : "Pair"}</button>
          </form>
          <SetOnceHint />
        </>
      )}
    </Step>
  );
}

function useJob(id?: string) {
  const [job, setJob] = useState<Job | null>(null);
  const live = useRef(id);
  live.current = id;
  useEffect(() => {
    if (!id) {
      setJob(null);
      return;
    }
    const load = () => api.get<Job>("api/jobs/" + id).then((j) => live.current === id && setJob(j), () => {});
    void load();
    const t = window.setInterval(load, 1200);
    return () => window.clearInterval(t);
  }, [id]);
  return job;
}

function JobBar({ job }: { job: Job }) {
  return (
    <div className="pjob">
      <progress value={job.uploaded} max={job.total || 1} />
      <span className="muted small">{job.total ? `Uploading badge images: ${job.uploaded} of ${job.total}` : "Working…"}</span>
    </div>
  );
}

const SCORES: Record<string, string> = { rating_imdb: "8.4", rating_tmdb: "79%", rating_rt: "91%", rating_rt_audience: "88%" };

type Title = {
  title: string; year?: number; kind: string; series?: string; image: string;
  badges?: Record<string, string>; ratings?: Record<string, number>;
  /** Its page in the web player: the age rating, minutes, a series' counts and its scores (of 100) by source. */
  rating?: string; runtime?: number; seasons?: number; episodes?: number;
  scores?: Record<string, { score: number; votes?: number }>;
  player?: { saved: boolean; icons: RatingIcons; age?: AgeMark };
  iconsDir: string;
};

/** The look before BadgARR's Rating Icons are saved, or when it did not say. */
const PLAIN = {
  scale: 1.5, modes: {}, scales: {}, look: "row", titleBadges: "on", certifiedFreshAt: 75, verifiedHotAt: 90, mustSeeAt: 81, top250Style: "icon",
} as unknown as RatingIcons;

/** What a source's score of 100 is on its own scale, for those that do not count to 100. */
const OUT_OF: Record<string, number> = { imdb: 10, tvdb: 10, letterboxd: 5, rogerebert: 4 };

// The badge row of a title's page in the web player (webplayer.js): Silo's
// badges in its settings' order. A combined badge stands for its parts, on
// posters too. The age rating is one of the chips above the row.
const ROW = ["resolution_hdr_audio", "resolution_hdr", "resolution", "hdr", "audio", "audio_channels", "video_codec", "container", "aspect_ratio",
  "release_type", "edition", "original_language", "studio", "network", "show_status"];
const PARTS: Record<string, string[]> = { resolution_hdr_audio: ["resolution_hdr", "resolution", "hdr", "audio"], resolution_hdr: ["resolution", "hdr"] };

// Silo's names for a file's values, as the badge value keys spell them.
const ALIASES: Record<string, Record<string, string>> = {
  resolution: { "4k": "2160p", uhd: "2160p", "2k": "1440p", qhd: "1440p", fhd: "1080p", hd: "720p", sd: "480p" },
  hdr: { dolbyvision: "DV", dolbyvisionhdr10: "DV HDR10", dolbyvisionhdr10plus: "DV HDR10+", dolbyvisionhlg: "DV HLG", hdr10plus: "HDR10+" },
  audio: { dolbyatmos: "Atmos", dolbytruehd: "TrueHD", truehdatmos: "Atmos", dtshdma: "DTS-HD", dtshdmasteraudio: "DTS-HD", eac3: "EAC3", ddp: "EAC3", dolbydigitalplus: "EAC3", ac3: "AC3", dd: "AC3", dolbydigital: "AC3" },
  audio_channels: { "20": "Stereo", stereo: "Stereo", "10": "Mono", mono: "Mono" },
  video_codec: { hevc: "H.265", h265: "H.265", x265: "H.265", avc: "H.264", h264: "H.264", x264: "H.264" },
};
const norm = (s: string) => s.toLowerCase().replace(/\+/g, "plus").replace(/[^a-z0-9]/g, "");

/** valueImage finds the image Silo shows for a title's value of a badge. */
function valueImage(b: CurrentBadge, value: string) {
  const n = norm(value), alias = ALIASES[b.id]?.[n];
  return b.values.find((v) => norm(v.key) === n || (alias && v.key === alias));
}

/** covered are the parts of the combined badges that have an image for the title. */
function covered(cur: Current, title: Title): Set<string> {
  const out = new Set<string>();
  for (const b of cur.badges) {
    const value = title.badges?.[b.id];
    if (PARTS[b.id] && b.enabled && !out.has(b.id) && value && valueImage(b, value)) PARTS[b.id].forEach((p) => out.add(p));
  }
  return out;
}

/** BadgARR's invisible image (2 by 120 pixels) hides a value on posters; in a row it would leave a gap. */
const hideBlank = (e: React.SyntheticEvent<HTMLImageElement>) => {
  const i = e.currentTarget;
  if (i.naturalWidth <= 4 && i.naturalHeight >= i.naturalWidth * 20) i.style.display = "none";
};

/** PlayerPreview is the title's page in Silo's web player, as BadgARR dresses it. */
function PlayerPreview({ cur, title, label }: { cur: Current; title: Title; label: string }) {
  const ri = { ...PLAIN, ...title.player?.icons, modes: title.player?.icons.modes || {}, scales: title.player?.icons.scales || {} };
  const sample: PlayerTitle = { title: label, scores: {}, votes: {}, tv: title.kind !== "movie" };
  for (const [id, r] of Object.entries(title.scores || {})) {
    sample.scores[id] = (r.score * (OUT_OF[id] || 100)) / 100;
    if (r.votes) sample.votes[id] = r.votes;
  }
  const skip = covered(cur, title);
  const seen = new Set<string>();
  const row = ROW.flatMap((id) => {
    const b = cur.badges.find((x) => x.id === id), value = title.badges?.[id];
    if (!b || !value || skip.has(id) || !(b.enabled || ri.pageOnly?.includes(id))) return [];
    const v = valueImage(b, value);
    if (!v || seen.has(v.image)) return [];
    seen.add(v.image);
    return [<img key={id} src={v.image} alt={value} title={`${b.label}: ${value}`} onLoad={hideBlank} onError={(e) => (e.currentTarget.style.display = "none")} />];
  });
  const top = ri.titleBadges === "off" ? null : (
    <TitleBadges ri={ri} year={title.year} rating={title.rating} mark={title.player?.age} runtime={title.runtime} seasons={title.seasons} episodes={title.episodes}>
      {row.length ? row : null}
    </TitleBadges>
  );
  return <PlayerPage ri={ri} dir={title.iconsDir} sample={sample} top={top} />;
}

/** scoreOf formats a title's score: IMDb out of 10, the others as a
 * percentage. Rotten Tomatoes is always a percentage; only TMDb may come
 * out of 10. */
function scoreOf(id: string, t: Title | null) {
  const v = t?.ratings?.[id];
  if (v === undefined) return t ? "" : SCORES[id];
  if (id === "rating_imdb") return v.toFixed(1);
  return `${Math.round(id === "rating_tmdb" && v <= 10 ? v * 10 : v)}%`;
}

function CurrentCard({ s }: { s: Status }) {
  const [cur, setCur] = useState<Current | null>(null);
  const [err, setErr] = useState("");
  const [title, setTitle] = useState<Title | null>(null);
  const [shuffling, setShuffling] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const stamp = `${s.silo.ok}|${s.badgarr.lastApplied}|${s.badgarr.running}`;
  useEffect(() => {
    if (!s.silo.ok) return;
    // Only the newest request may change the card.
    let live = true;
    api.get<Current>("api/current").then(
      (c) => {
        if (live) {
          setCur(c);
          setErr("");
        }
      },
      (e) => {
        if (live) setErr(errText(e));
      },
    );
    return () => {
      live = false;
    };
  }, [stamp, s.silo.ok, attempt]);
  // A preview that failed to load tries again at the next status poll.
  const failed = !!err;
  useEffect(() => {
    if (failed) setAttempt((n) => n + 1);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [s]);
  // A random title from Silo's library dresses the preview.
  const shuffle = useCallback(async (skip = "") => {
    setShuffling(true);
    try {
      setTitle(await api.get<Title>("api/poster" + (skip ? "?skip=" + encodeURIComponent(skip) : "")));
    } catch {
      /* the preview stays plain */
    }
    setShuffling(false);
  }, []);
  useEffect(() => {
    if (s.silo.ok) shuffle();
  }, [s.silo.ok, shuffle]);
  const badges: PosterBadge[] = [];
  if (cur) {
    const parts = title ? covered(cur, title) : new Set<string>();
    for (const b of cur.badges.filter((b) => b.enabled && !parts.has(b.id))) {
      if (title) {
        // The title's own value: its image, or Silo's text badge.
        const value = title.badges?.[b.id];
        if (!value) continue;
        const v = valueImage(b, value);
        // Without an image for the title a combined badge leaves its parts to show.
        if (!v && PARTS[b.id]) continue;
        badges.push({ key: b.id, image: v?.image, text: v ? b.label : value, position: b.position });
      } else if (b.values.length) {
        badges.push({ key: b.id, image: b.values[0].image, text: b.label, position: b.position });
      }
    }
    for (const r of cur.ratings.filter((r) => r.enabled)) {
      const score = scoreOf(r.id, title);
      if (title && !score) continue;
      badges.push({ key: r.id, image: r.image || undefined, text: r.label.replace(/ \(.*\)$/, ""), position: r.position, score, rating: true });
    }
  }
  const label = title ? (title.kind === "episode" && title.series ? title.series : title.title) + (title.year ? ` (${title.year})` : "") : "A poster in Silo";
  return (
    <section className="panel">
      <div className="phd">
        <h2>How your titles look</h2>
        {cur && <span className="sub">{cur.images} of {cur.imageLimit} badge images in Silo's library · size {Math.round((cur.level || 1) * 100)}%</span>}
      </div>
      {!s.silo.ok ? (
        <p className="muted" style={{ margin: 0 }}>Connect to Silo to see the badges it shows.</p>
      ) : err ? (
        <div className="rmsg bad">
          {err}{" "}
          <button className="btn ghost sm" onClick={() => setAttempt((n) => n + 1)}>Try again</button>
        </div>
      ) : !cur ? (
        <p className="muted" style={{ margin: 0 }}>Loading…</p>
      ) : (
        <div className="pnow">
          <div className="pposter">
            <h3 className="pview">Poster</h3>
            <Poster badges={badges} level={cur.level} preset={cur.preset} width={200} title={label} image={title?.image} />
            <div className="pptitle">
              {!title && <span>{label}</span>}
              <button className="btn ghost sm" onClick={() => shuffle(title?.title)} disabled={shuffling} title="Show another title from Silo"><Icon name="sync" />Shuffle</button>
            </div>
          </div>
          {title && (
            <div className="pplayer">
              <h3 className="pview">Web player</h3>
              <PlayerPreview cur={cur} title={title} label={label} />
              <p className="muted small" style={{ margin: 0 }}>
                {!title.player
                  ? "The usual look: BadgARR did not say which one you chose. It needs the BadgARR website of this plug-in's version."
                  : <>The look you chose under <b>Rating Icons</b> on BadgARR{title.player.saved ? "" : " (not saved there yet: these are the defaults)"}. It shows in Silo's web player when you open it through BadgARR or with BadgARR's add-on.</>}
              </p>
            </div>
          )}
        </div>
      )}
    </section>
  );
}
