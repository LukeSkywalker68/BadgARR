import { useEffect, useMemo, useState, type ReactNode } from "react";
import { Icon, type IconName } from "../shared/icons";
import { copyText } from "../shared/format";
import { errText } from "../shared/api";
import { Wordmark } from "../shared/Logo";
import { Poster, type PosterBadge } from "../shared/Poster";
import { api, useApp } from "./state";
import { Badge } from "./Badge";
import { usePosters } from "./posters";
import type { CatalogPack, Filter, Pack, PosterItem } from "./types";

// The top of the packs page: a hero whose Streams card shows popular packs'
// real badges on release names, quick-start steps for visitors, and a
// banner with a wall of posters. When the user's Silo servers sent titles,
// the card and the wall use those (their posters and file names);
// otherwise the built-in samples.

export const GUIDE = "https://github.com/LukeSkywalker68/BadgARR/blob/main/docs/guide.md";

const FEATURED = 8; // packs the Streams card cycles through
const NAMES = 8; // release names matched at once (the server takes up to 8)
const ROWS = 3; // release names the Streams card shows
const COLS = 6; // posters per row on the wall
const TILES = 2 * COLS; // posters on the wall
const EVERY = 7000; // ms each pack stays in the card

type ShowItem = {
  id: string; title: string; meta: string; summary: string; fileName: string; image?: string; server?: string; ratings?: Record<string, number>;
};
type Matched = { filters: Filter[]; matches: number[][] };

const pad = (n?: number) => String(n || 0).padStart(2, "0");

/** releaseSummary is the resolution and source of a release name, such as "4K REMUX". */
export function releaseSummary(name: string): string {
  const n = name.toLowerCase();
  const res = /2160p|\b4k\b|\buhd\b/.test(n) ? "4K" : (/\b(1080|720|576|480)p\b/.exec(n)?.[0] ?? "");
  let src = "";
  if (n.includes("remux")) src = "REMUX";
  else if (/web-?dl/.test(n)) src = "WEB-DL";
  else if (n.includes("webrip")) src = "WEBRip";
  else if (/blu-?ray|bdrip/.test(n)) src = "BluRay";
  else if (n.includes("hdtv")) src = "HDTV";
  return [res, src].filter(Boolean).join(" ");
}

const toItem = (p: PosterItem): ShowItem => ({
  id: p.id,
  title: p.kind === "episode" && p.series ? p.series : p.title,
  meta: p.kind === "episode" ? `S${pad(p.season)}E${pad(p.episode)}` : p.year ? String(p.year) : "",
  summary: releaseSummary(p.fileName),
  fileName: p.fileName,
  image: p.image,
  server: p.server,
  ratings: p.ratings,
});

// One answer per pack and set of names for the visit; a failure may be retried.
const matched = new Map<string, Promise<Matched>>();
function loadMatches(url: string, names: string[]): Promise<Matched> {
  const key = url + "\n" + names.join("\n");
  let hit = matched.get(key);
  if (!hit) {
    hit = Promise.all([
      api.get<Pack>("/api/pack?url=" + encodeURIComponent(url)),
      api.post<{ matches: number[][] }>("/api/test", { url, names }),
    ]).then(([pack, test]) => ({ filters: pack.filters, matches: test.matches }));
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

const RATING_TEXT: Record<string, string> = { rating_imdb: "IMDb", rating_tmdb: "TMDB", rating_rt: "RT", rating_rt_audience: "Audience" };

/** score formats a rating as Silo shows it: IMDb out of 10, the others in percent. */
function score(id: string, v: number) {
  if (id === "rating_imdb") return v.toFixed(1);
  return `${Math.round(id === "rating_tmdb" && v <= 10 ? v * 10 : v)}%`;
}

/** wallBadges are a wall poster's badges, where Silo would draw them: the
 * pack's first matches in the top corner, the title's ratings on the right
 * edge, clear of a drawn cover's title at the bottom. */
function wallBadges(data: Matched | undefined, row: number, it: ShowItem): PosterBadge[] {
  const out: PosterBadge[] = badgesFor(data, row, 3).map(({ i, f }) => ({ key: "b" + i, image: f.imageURL, text: f.name, position: "top-left" }));
  for (const [id, v] of Object.entries(it.ratings || {})) {
    if (RATING_TEXT[id] && typeof v === "number" && v > 0) out.push({ key: id, text: RATING_TEXT[id], score: score(id, v), position: "right-edge", rating: true });
  }
  return out;
}

type Showcase = {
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

function useShowcase(packs: CatalogPack[]): Showcase {
  const { silo, samples } = usePosters();
  const fromSilo = silo.some((p) => p.image);
  const items = useMemo(() => (fromSilo ? silo.filter((p) => p.image) : samples).slice(0, NAMES).map(toItem), [fromSilo, silo, samples]);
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
            <p>Every Nuvio badge pack in one place. Test them on real release names, then send your pick to Silo.</p>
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
  const { pack, items, data, error, featured, idx, setIdx, setPaused, fromSilo } = show;
  if (!pack) return null;
  const link = "#/pack/" + encodeURIComponent(pack.url);
  const badgeRow = (row: number) => {
    if (error) return <span className="hsr-note">{error}</span>;
    if (!data) return <span className="hsr-note">Matching badges…</span>;
    const list = badgesFor(data, row, 6);
    if (!list.length) return <span className="hsr-note">No badge in this pack fits this release.</span>;
    return list.map(({ i, f }) => <Badge key={i} f={f} />);
  };
  return (
    <div className="streams-col" onMouseEnter={() => setPaused(true)} onMouseLeave={() => setPaused(false)} onFocus={() => setPaused(true)} onBlur={() => setPaused(false)}>
      <div className="hero-card streams">
        <div className="streams-bar">
          <span className="win-dots" aria-hidden="true"><i /><i /><i /></span>
          <b>{fromSilo ? "From your Silo" : "Streams"}</b>
          <a className="streams-pack" href={link} title={"Open " + pack.name}>{pack.name}</a>
        </div>
        {items.slice(0, ROWS).map((it, row) => (
          <div className="hsr" key={it.id}>
            {it.image && <img className="hsr-poster" src={it.image} alt="" loading="lazy" />}
            <div className="hsr-body">
              <div className="hsr-title">
                <b>{it.title}</b>
                {it.meta && <span>{it.meta}</span>}
                {it.summary && <span className="sep">{it.summary}</span>}
              </div>
              <div className="hsr-file" title={it.fileName}>{it.fileName}</div>
              <div className="hsr-badges" aria-live="polite">{badgeRow(row)}</div>
            </div>
          </div>
        ))}
      </div>
      <div className="streams-dots" role="group" aria-label="Featured packs">
        {featured.map((p, i) => (
          <button key={p.url} className={i === idx ? "on" : ""} aria-label={"Show " + p.name} aria-pressed={i === idx} onClick={() => setIdx(i)} />
        ))}
      </div>
      <div className="streams-btns">
        <button className="btn primary" onClick={() => void copyText(pack.url, toast, "Badge URL copied.")}>Copy badge URL</button>
        <a className="btn" href={link}>Preview &amp; edit</a>
      </div>
      <p className="streams-caption">Real badges from each pack, matched live against these release names.</p>
    </div>
  );
}

const STEPS: { icon: IconName; title: string; text: string }[] = [
  { icon: "packs", title: "Pick a pack", text: "Browse every pack below and preview it on real release names." },
  { icon: "link", title: "Connect Silo", text: "Install the BadgARR plug-in in Silo, then pair it with this site." },
  { icon: "check", title: "Apply", text: "Sign in and press Apply on a pack: the plug-in puts its badges on your posters within a minute." },
];

/** QuickStart tells a visitor who is not signed in how BadgARR works. */
function QuickStart() {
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
