import { useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type PointerEvent, type ReactNode } from "react";
import { Icon, type IconName } from "../shared/icons";
import { copyText } from "../shared/format";
import { errText } from "../shared/api";
import { Wordmark } from "../shared/Logo";
import { Poster, type PosterBadge } from "../shared/Poster";
import { MARKS, posterScore } from "../shared/siloStyle";
import { api, useApp } from "./state";
import { artURL, plateOf, STANDARD } from "./art";
import { iconPosterBadges } from "./profileKit";
import { usePosters } from "./posters";
import type { CatalogPack, Filter, Look, Pack, PosterItem, ProfileSummary, RatingIconsState } from "./types";

// The top of the packs page: a hero whose card turns through posters with
// popular packs' real badges, quick-start steps for visitors, and a banner
// with a wall of posters. When the user's Silo servers sent titles, the card
// and the wall use those (their posters and file names); otherwise the
// built-in samples.

export const GUIDE = "https://github.com/LukeSkywalker68/BadgARR/blob/main/docs/guide.md";

const FEATURED = 8; // packs the card cycles through
const NAMES = 8; // release names matched at once (the server takes up to 8), so the most posters the card turns through
const COLS = 6; // posters per row on the wall
const TILES = 2 * COLS; // posters on the wall
const EVERY = 9000; // ms each pack stays in the card
const TOSS = 4200; // ms a poster stays on top of the stack
// How a poster lies, by its place in the stack: right of the middle (in
// poster widths), turned (degrees), its size and how dark it is. First the one
// just tossed to the left, then the top one and those below it; the last is
// out of sight.
const POSES = [[-0.53, -14, 1.04, 0], [0, -2, 1, 0], [0.37, 7, 0.86, 0.5], [0.63, 13, 0.73, 0.75], [0.7, 16, 0.55, 0.9]];
const FLICK = 0.35; // px per ms: a finger this fast tosses a poster, however short its way

export type ShowItem = {
  id: string; title: string; meta: string; fileName: string; image?: string; server?: string; ratings?: Record<string, number>;
};
/** kinds names the Silo badge each matching badge is one of, by its number in the pack. */
export type Matched = { filters: Filter[]; matches: number[][]; kinds?: Record<string, string> };

export const toItem = (p: PosterItem): ShowItem => ({
  id: p.id,
  title: p.kind === "episode" && p.series ? p.series : p.title,
  meta: p.kind === "episode" ? "TV show" : p.year ? String(p.year) : "",
  fileName: p.fileName,
  image: p.image,
  server: p.server,
  ratings: p.ratings,
});

/** mixed puts movies and shows in turn, so a few titles show both. */
export function mixed(list: PosterItem[]): PosterItem[] {
  const shows = list.filter((p) => p.kind === "episode"), movies = list.filter((p) => p.kind !== "episode");
  return Array.from({ length: Math.max(shows.length, movies.length) }, (_, i) => [movies[i], shows[i]]).flat().filter(Boolean);
}

// One answer per pack and set of names for the visit; a failure may be retried.
const matched = new Map<string, Promise<Matched>>();
export function loadMatches(url: string, names: string[]): Promise<Matched> {
  const key = url + "\n" + names.join("\n");
  let hit = matched.get(key);
  if (!hit) {
    hit = Promise.all([
      api.get<Pack>("/api/pack?url=" + encodeURIComponent(url)),
      api.post<{ matches: number[][]; kinds?: Record<string, string> }>("/api/test", { url, names, kinds: true }),
    ]).then(([pack, test]) => ({ filters: pack.filters, ...test }));
    matched.set(key, hit);
    hit.catch(() => matched.delete(key));
  }
  return hit;
}

/** badgesFor lists the badges a pack has for one release name, in pack order. */
function badgesFor(data: Matched | undefined, row: number, max: number): { i: number; f: Filter }[] {
  const hits = [...(data?.matches[row] || [])].sort((a, b) => a - b).slice(0, max);
  return hits.map((i) => ({ i, f: data!.filters[i] })).filter((x) => x.f);
}

/** wallBadges are a wall poster's badges, where Silo would draw them: the
 * pack's first matches in the top corner, the title's ratings on the right
 * edge, clear of a drawn cover's title at the bottom. */
function wallBadges(data: Matched | undefined, row: number, it: ShowItem): PosterBadge[] {
  const out: PosterBadge[] = badgesFor(data, row, 3).map(({ i, f }) => ({ key: "b" + i, image: f.imageURL, text: f.name, position: "top-left" }));
  for (const [id, v] of Object.entries(it.ratings || {})) {
    if (MARKS[id] && typeof v === "number" && v > 0) out.push({ key: id, score: posterScore(id, v), position: "right-edge" });
  }
  return out;
}

// Where Silo's badges go on the card's posters, in this order: what the
// file is on top, where it comes from and its sound and codec at the bottom.
const PLACES: Record<string, string[]> = {
  "top-left": ["resolution_hdr_audio", "resolution_hdr", "resolution", "hdr", "audio"],
  "bottom-left": ["edition", "release_type", "container"],
  "bottom-right": ["audio_channels", "video_codec"],
};
const CARD_LEVEL = 0.8; // the badges' size on the card's posters
const CARD_SCORES = 1.3; // and its scores', drawn larger than in Silo so they read on a small card

/** cardBadges are a title's badges on the card: the pack's badge for each of
 * Silo's badges its file has, and the title's scores, where Silo shows them. */
export function cardBadges(data: Matched | undefined, row: number, it: ShowItem, marks: PosterBadge[], look: Look | null): PosterBadge[] {
  const out: PosterBadge[] = [];
  const hits = [...(data?.matches[row] || [])].sort((a, b) => a - b);
  const add = (i: number, position: string) => {
    const f = data!.filters[i];
    out.push({ key: "b" + i, image: f.imageURL ? artURL(f.imageURL, plateOf(f), look) : undefined, text: f.name, position });
  };
  if (data?.kinds) {
    for (const [position, kinds] of Object.entries(PLACES))
      for (const kind of kinds) {
        const i = hits.find((i) => data.kinds![i] === kind);
        if (i !== undefined) add(i, position);
      }
  } else for (const i of hits.slice(0, 3)) add(i, "top-left");
  for (const m of marks) {
    const v = it.ratings?.[m.key];
    if (typeof v !== "number" || v <= 0) continue;
    out.push({ ...m, position: "right-edge", score: posterScore(m.key, v) });
  }
  return out;
}

/** useMarks are the rating logos on the card's posters: the ones the user
 * chose for posters on the Rating Icons page, else the official ones. */
export function useMarks(): PosterBadge[] {
  const { me, kit } = useApp();
  const [marks, setMarks] = useState<PosterBadge[]>([]);
  useEffect(() => {
    let live = true;
    const icons = me.user ? api.get<RatingIconsState>("/api/rating-icons").catch(() => null) : Promise.resolve(null);
    void Promise.all([kit(), icons]).then(([k, ri]) => {
      const own = ri?.saved ? iconPosterBadges(ri.icons, ri.dir, k, () => undefined) : [];
      if (live) setMarks(own.length ? own : k.ratings.map((b) => ({ key: b.id, image: b.logos[0]?.url, text: b.label })));
    }, () => undefined);
    return () => {
      live = false;
    };
  }, [me.user, kit]);
  return marks;
}

/** useCardLook is how the card draws badges: as the profile on the user's
 * Silo does, which a pack sent to Silo keeps too; undefined until known. */
export function useCardLook(): Look | null | undefined {
  const { me } = useApp();
  const [look, setLook] = useState<Look | null | undefined>(me.user ? undefined : STANDARD);
  useEffect(() => {
    let live = true;
    if (!me.user) return setLook(STANDARD);
    api.get<{ profiles: ProfileSummary[] }>("/api/profiles").then(({ profiles }) => {
      const used = profiles.find((p) => p.servers) || profiles[0]; // newest first
      if (live) setLook(used ? used.look || null : STANDARD);
    }, () => live && setLook(STANDARD));
    return () => {
      live = false;
    };
  }, [me.user]);
  return look;
}

export type Showcase = {
  items: ShowItem[];
  fromSilo: boolean;
  featured: CatalogPack[];
  pack?: CatalogPack;
  idx: number;
  setIdx: (i: number) => void;
  setPaused: (p: boolean) => void;
  data?: Matched;
  error: string;
};

export function useShowcase(packs: CatalogPack[]): Showcase {
  const { silo, samples } = usePosters();
  const fromSilo = silo.some((p) => p.image);
  const items = useMemo(() => mixed(fromSilo ? silo.filter((p) => p.image) : samples).slice(0, NAMES).map(toItem), [fromSilo, silo, samples]);
  const featured = useMemo(
    () => packs.filter((p) => p.badges > 0).sort((a, b) => (b.popularity || 0) - (a.popularity || 0)).slice(0, FEATURED),
    [packs],
  );
  const [idx, setIdx] = useState(0);
  const [paused, setPaused] = useState(false);
  const pack = featured.length ? featured[idx % featured.length] : undefined;
  const names = items.map((i) => i.fileName);
  const key = pack && names.length ? pack.url + "\n" + names.join("\n") : "";
  const [result, setResult] = useState<{ key: string; data?: Matched; error?: string }>({ key: "" });

  useEffect(() => {
    if (!key || !pack) return;
    let live = true;
    loadMatches(pack.url, names).then(
      (data) => live && setResult({ key, data }),
      (e) => live && setResult({ key, error: errText(e) }),
    );
    return () => {
      live = false;
    };
    // key names the pack and the release names, so it is the only dependency.
  }, [key]);


  // The card moves to the next pack on its own, but not while the pointer
  // or focus is on it, the tab is hidden, or the user asks for less motion.
  useEffect(() => {
    if (paused || featured.length < 2 || globalThis.matchMedia?.("(prefers-reduced-motion: reduce)").matches) return;
    const t = setInterval(() => {
      if (!document.hidden) setIdx((i) => (i + 1) % featured.length);
    }, EVERY);
    return () => clearInterval(t);
  }, [idx, paused, featured.length]);

  const current = result.key === key ? result : undefined;
  return { items, fromSilo, featured, pack, idx, setIdx, setPaused, data: current?.data, error: current?.error || "" };
}

/** PacksTop is everything above the pack list. */
export function PacksTop({ packs, totalBadges, creators, search }: { packs: CatalogPack[]; totalBadges: number; creators: number; search: ReactNode }) {
  const { me } = useApp();
  const show = useShowcase(packs);
  return (
    <>
      <section className="hero">
        <div className="hero-grid" aria-hidden="true" />
        <div className="hero-glow a" aria-hidden="true" />
        <div className="hero-glow b" aria-hidden="true" />
        <div className="hero-inner">
          <div className="hero-copy">
            <span className="hero-pill"><span><Icon name="packs" /></span>Badge packs for Silo</span>
            <h1>
              Every badge pack.<br />
              <span className="grad-text">Ready for Silo.</span>
            </h1>
            <p>Every Nuvio badge pack in one place. See them on {show.fromSilo ? "your own" : "real"} posters, then send your pick to Silo.</p>
            {search}
            <div className="hero-stats">
              <div><b>{packs.length}</b><span>packs</span></div>
              <div><b>{totalBadges.toLocaleString()}</b><span>badges</span></div>
              <div><b>{creators}</b><span>creators</span></div>
            </div>
          </div>
          <StreamsCard show={show} />
        </div>
      </section>
      {!me.user && <QuickStart />}
      <SiloBanner show={show} />
      <div className="sec-head">
        <div>
          <div className="eyebrow">Browse</div>
          <h2>All packs</h2>
        </div>
      </div>
    </>
  );
}

function StreamsCard({ show }: { show: Showcase }) {
  const { toast } = useApp();
  const { pack, error, featured, idx, setIdx, setPaused, fromSilo } = show;
  const still = !!globalThis.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
  const [turning, setTurning] = useState(!still);
  if (!pack) return null;
  const link = "#/pack/" + encodeURIComponent(pack.url);
  return (
    <div className="streams-col" onMouseEnter={() => setPaused(true)} onMouseLeave={() => setPaused(false)} onFocus={() => setPaused(true)} onBlur={() => setPaused(false)}>
      <div className="hero-card streams">
        <div className="streams-bar">
          <span className="win-dots" aria-hidden="true"><i /><i /><i /></span>
          <b>{fromSilo ? "From your Silo" : "Sample titles"}</b>
          <a className="streams-pack" href={link} title={"Open " + pack.name}>{pack.name}</a>
        </div>
        <Carousel show={show} turning={turning} />
        {error && <p className="car-note">{error}</p>}
      </div>
      <div className="streams-dots" role="group" aria-label="Featured packs">
        {featured.map((p, i) => (
          <button key={p.url} className={i === idx ? "on" : ""} aria-label={"Show " + p.name} aria-pressed={i === idx} onClick={() => setIdx(i)} />
        ))}
        <button className="car-play" aria-label={turning ? "Stop the posters" : "Let the posters turn"} title={turning ? "Stop the posters" : "Let the posters turn"} onClick={() => setTurning(!turning)}>
          <svg viewBox="0 0 24 24" aria-hidden="true">{turning ? <path d="M8 5v14M16 5v14" /> : <path d="M8 5.5v13L18.5 12z" />}</svg>
        </button>
      </div>
      <div className="streams-btns">
        <button className="btn primary" onClick={() => void copyText(pack.url, toast, "Badge URL copied.")}>Copy badge URL</button>
        <a className="btn" href={link}>Preview &amp; edit</a>
      </div>
      <p className="streams-caption">Real badges from each pack, on {fromSilo ? "titles from your Silo" : "sample titles"}.</p>
    </div>
  );
}

/** pose is how a poster lies at a place in the stack, also between two while it is dragged. */
function pose(place: number) {
  const i = Math.min(POSES.length - 2, Math.max(0, Math.floor(place) + 1));
  return POSES[i].map((v, n) => v + (POSES[i + 1][n] - v) * (place + 1 - i));
}

const mod = (n: number, by: number) => ((n % by) + by) % by;
const part = (n: number) => Math.min(1, Math.max(0, n));

/** Carousel is the posters on a stack, without an end: the one on top is
 * tossed to the left and the next ones move up, by itself or by hand. A swipe
 * to the right brings the one before back. */
export function Carousel({ show, turning }: { show: Showcase; turning: boolean }) {
  const { items, data, fromSilo, pack, featured, idx } = show;
  const marks = useMarks();
  const look = useCardLook();
  // The next pack's badges load while this one shows, so they are there when
  // its turn comes.
  const next = data && look !== undefined && featured.length > 1 ? featured[(idx + 1) % featured.length].url : "";
  useEffect(() => {
    if (!next) return;
    const t = setTimeout(() => {
      loadMatches(next, items.map((i) => i.fileName)).then((d) => {
        for (const [n, it] of items.entries()) for (const b of cardBadges(d, n, it, [], look!)) if (b.image) new Image().src = b.image;
      }, () => undefined);
    }, 1500);
    return () => clearTimeout(t);
  }, [next, items, look]);
  const box = useRef<HTMLDivElement>(null);
  const pile = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  const [at, setAt] = useState(0); // goes on counting past the last poster, and below 0
  useEffect(() => {
    if (!box.current) return;
    const watch = new ResizeObserver(([e]) => setWidth(e.contentRect.width));
    watch.observe(box.current);
    return () => watch.disconnect();
  }, []);
  const w = Math.min(290, Math.round(width * 0.475));
  const turns = items.length > 1;
  // The one on top, two below it, one waiting out of sight and the one just
  // tossed; a short list lies there more than once.
  const slots = turns ? Math.ceil(5 / items.length) * items.length : items.length;
  const now = turns ? mod(at, items.length) : 0;

  // The finger or mouse on the stack: where it began, and how far it has moved (px).
  const drag = useRef<{ id: number; x: number; y: number; dx: number; held: boolean; trail: { t: number; x: number }[] } | null>(null);
  const away = useRef(0); // px to the left a hand tossed the last one
  const [rests, setRests] = useState(0); // counts each time it is let go: the one on top then gets its full time

  // lay puts every poster in its place, or under a finger on the way to the
  // next one (left) or the one before (right).
  const lay = () => {
    const dx = drag.current?.held ? drag.current.dx : 0;
    const to = dx / (-POSES[0][0] * w);
    for (const [slot, card] of pile.current!.querySelectorAll<HTMLElement>(".stk-card").entries()) {
      const place = turns ? mod(slot - at, slots) : slot;
      const tossed = turns && place === slots - 1;
      let p = Math.min(3, place) + Math.max(-1, Math.min(1, to));
      if (tossed) p = -1 + part(to);
      else if (!place && dx < 0) p = to; // as far as the finger goes
      const [x, turn, size, dark] = pose(Math.min(3, p));
      const seen = tossed ? part(2 * to) : part(p < 0 ? 1.6 + p : 3 - p);
      card.style.transform = `translateX(${tossed && dx <= 0 ? Math.min(x * w, away.current) : x * w}px) rotate(${turn}deg) scale(${size})`;
      card.style.opacity = String(seen);
      card.style.zIndex = String(tossed ? 4 : Math.max(0, 3 - place));
      card.style.setProperty("--dark", String(dark));
    }
  };
  useLayoutEffect(lay);

  const step = (by: number, from = 0) => {
    away.current = from;
    setAt((i) => i + by);
  };
  useEffect(() => {
    if (!turning || !turns) return;
    // A finger, or a mouse pointer on the stack, keeps the poster on top.
    const over = () => globalThis.matchMedia?.("(hover: hover)").matches && pile.current?.matches(":hover");
    const t = setInterval(() => !document.hidden && !drag.current && !over() && step(1), TOSS);
    return () => clearInterval(t);
  }, [turning, turns, at, rests]);

  const grab = (e: PointerEvent) => {
    if (!turns || !e.isPrimary || e.button) return;
    drag.current = { id: e.pointerId, x: e.clientX, y: e.clientY, dx: 0, held: false, trail: [] };
    pile.current!.setPointerCapture(e.pointerId); // so its end is heard outside too
  };
  const pull = (e: PointerEvent) => {
    const d = drag.current;
    if (!d || e.pointerId !== d.id) return;
    if (!d.held) {
      const far = Math.abs(e.clientX - d.x);
      if (far < 6 || far < Math.abs(e.clientY - d.y)) return;
      d.held = true;
      d.x = e.clientX;
      pile.current!.classList.add("held");
    }
    d.trail = [...d.trail.filter((p) => e.timeStamp - p.t < 90), { t: e.timeStamp, x: e.clientX }];
    d.dx = e.clientX - d.x;
    lay();
  };
  const drop = (e: PointerEvent) => {
    const d = drag.current;
    if (!d || e.pointerId !== d.id) return;
    drag.current = null;
    setRests((n) => n + 1);
    if (!d.held) return;
    pile.current!.classList.remove("held");
    const from = d.trail.find((p) => e.timeStamp - p.t < 90);
    const speed = from ? (d.x + d.dx - from.x) / Math.max(1, e.timeStamp - from.t) : 0;
    const far = Math.abs(speed) > FLICK ? speed * d.dx > 0 : Math.abs(d.dx) > 0.3 * w;
    if (far && e.type === "pointerup") step(d.dx < 0 ? 1 : -1, d.dx - 0.2 * w);
    else lay();
  };

  const top = items[now] as ShowItem | undefined;
  return (
    <div className="stk" ref={box} role="group" aria-roledescription="carousel" style={{ "--w": `${w}px` } as CSSProperties}
      aria-label={(fromSilo ? "Titles from your Silo" : "Sample titles") + (pack ? ` with ${pack.name}'s badges` : "")}>
      <div className={"stk-pile" + (turns ? " turns" : "")} ref={pile} onPointerDown={grab} onPointerMove={pull} onPointerUp={drop} onPointerCancel={drop} onDragStart={(e) => e.preventDefault()}>
        {items.map((it) => it.image && <img key={it.id} className={"stk-glow" + (it === top ? " on" : "")} src={it.image} alt="" referrerPolicy="no-referrer" />)}
        {w > 0 && Array.from({ length: slots }, (_, slot) => {
          const n = slot % items.length;
          return (
            <div key={slot} className="stk-card" aria-hidden={turns && mod(slot - at, slots) !== 0}>
              <Poster width={w} image={items[n].image} title={items[n].title} level={CARD_LEVEL} scores={CARD_SCORES} badges={cardBadges(look === undefined ? undefined : data, n, items[n], marks, look || null)} />
            </div>
          );
        })}
      </div>
      <div className="stk-cap" aria-live={turning ? "off" : "polite"}>
        {top && <p key={at}><b>{top.title}</b>{top.meta && <span>{top.meta}</span>}</p>}
      </div>
      {turns && (
        <div className="stk-dots" role="group" aria-label="Posters">
          {items.map((it, i) => <button key={it.id} className={i === now ? "on" : ""} aria-label={"Show " + it.title} aria-pressed={i === now} onClick={() => step(i - now)} />)}
        </div>
      )}
    </div>
  );
}

const STEPS: { icon: IconName; title: string; text: string }[] = [
  { icon: "packs", title: "Pick a pack", text: "Browse every pack below and preview it on real release names." },
  { icon: "link", title: "Connect Silo", text: "Install the BadgARR plug-in in Silo, then pair it with this site." },
  { icon: "check", title: "Apply", text: "Sign in and press Apply on a pack: the plug-in puts its badges on your posters within a minute." },
];

/** QuickStart tells a visitor who is not signed in how BadgARR works. */
export function QuickStart() {
  return (
    <section className="qs" aria-label="Quick start">
      <div className="sec-head">
        <div>
          <div className="eyebrow">Quick start</div>
          <h2>Up and running in three steps</h2>
        </div>
        <a className="sec-link" href={GUIDE} target="_blank" rel="noopener">
          Read the full guide <span aria-hidden="true">→</span>
        </a>
      </div>
      <div className="steps3">
        {STEPS.map((s, i) => (
          <div key={s.title} className="step3">
            <div className="step3-top">
              <span className="itile"><Icon name={s.icon} /></span>
              <span className="step3-n" aria-hidden="true">0{i + 1}</span>
            </div>
            <h3>{s.title}</h3>
            <p>{s.text}</p>
          </div>
        ))}
      </div>
    </section>
  );
}

/** SiloBanner shows a wall of posters, the user's own from Silo when there
 * are any, with the featured pack's badges on them. */
function SiloBanner({ show }: { show: Showcase }) {
  const { me } = useApp();
  const { items, fromSilo, pack, data } = show;
  let cta = { href: "#/settings/connections", label: "Connect a Silo server" };
  if (!me.user) cta = { href: "#/signin", label: "Sign in to connect Silo" };
  else if (fromSilo) cta = { href: "#/profiles", label: "Open your profiles" };
  const servers = [...new Set(items.map((i) => i.server).filter(Boolean))].join(", ");
  // Each row of the wall starts half a row later, so a short list does not
  // stack the same title twice in one column.
  const tiles = items.length ? Array.from({ length: TILES }, (_, i) => (i + Math.floor(i / COLS) * (COLS / 2)) % items.length) : [];
  return (
    <section className="silo-banner" aria-label="Your Silo library">
      <div className="sb-copy">
        <div className="eyebrow">{fromSilo ? "Your Silo library" : "New · Your Silo library"}</div>
        <h2>See your own posters, badged</h2>
        <p>Connect a Silo server and BadgARR tests every pack on your own titles, so you see each badge on your posters before Silo does.</p>
        <a className="btn primary lg" href={cta.href}>
          {cta.label} <span aria-hidden="true">→</span>
        </a>
      </div>
      <div className="sb-show">
        <div className="sb-text">
          <div className="sb-brand"><Wordmark size={22} /></div>
          <h3>
            Your library.<br />
            <span className="grad-text">Badged before Silo.</span>
          </h3>
          <p>
            {fromSilo ? "Posters and release names from your Silo server" : "Sample titles until a Silo server is connected"}
            {pack ? `, matched live against ${pack.name}.` : "."}
          </p>
          <div className="sb-chips">
            <span className="sb-chip on">{fromSilo ? `${items.length} titles from Silo` : "Connect Silo for your own titles"}</span>
            <span className="sb-chip">Source: {fromSilo ? servers || "your Silo server" : "built-in samples"}</span>
          </div>
        </div>
        <div className="sb-wall" aria-hidden="true">
          <div className="sb-grid">
            <div className="sb-lib">Library <span>/</span> {fromSilo ? "Your titles" : "Movies"}</div>
            {tiles.map((n, i) => {
              const it = items[n];
              return (
                <div className="sb-tile" key={i}>
                  <Poster width={84} image={it.image} title={it.title} badges={wallBadges(data, n, it)} />
                  <div className="sb-cap"><b>{it.title}</b><span>{it.meta}</span></div>
                </div>
              );
            })}
          </div>
        </div>
      </div>
    </section>
  );
}
