import { useEffect, useMemo, useRef, useState } from "react";
import { Icon, type IconName } from "../../shared/icons";
import { copyText } from "../../shared/format";
import { useApp, useLoad } from "../state";
import { useApply } from "../apply";
import type { CatalogPack } from "../types";

export type BgMode = "auto" | "dark" | "light";
// The gallery's filters survive moving between pages.
const gallery = { q: "", collection: "", type: "", sort: "popular", bg: "auto" as BgMode };
export const galleryBg = () => gallery.bg;
export const isLight = (p?: CatalogPack | null) => gallery.bg === "light" || (gallery.bg === "auto" && !!p && p.bg === "light");

export function Gallery({ favOnly }: { favOnly: boolean }) {
  const { catalog, favorites, me, toggleFavorite, toast } = useApp();
  const { data: cat, error } = useLoad(catalog, []);
  const { apply, element } = useApply();
  const [, redraw] = useState(0);
  const set = (k: keyof typeof gallery, v: string) => {
    (gallery as Record<string, string>)[k] = v;
    redraw((n) => n + 1);
  };
  const colName = useMemo(() => Object.fromEntries((cat?.collections || []).map((c) => [c.id, c.name])), [cat]);
  const heroSearch = useRef<HTMLInputElement>(null);
  // "/" jumps to the search box on the packs page, unless the user is typing or a dialog is open.
  useEffect(() => {
    if (favOnly) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "/" || e.ctrlKey || e.metaKey || e.altKey) return;
      const t = e.target as HTMLElement | null;
      if (t && (t.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(t.tagName))) return;
      if (document.querySelector(".modal")) return;
      e.preventDefault();
      heroSearch.current?.focus();
    };
    globalThis.addEventListener("keydown", onKey);
    return () => globalThis.removeEventListener("keydown", onKey);
  }, [favOnly]);
  if (error) return <div className="empty">{error.message}</div>;
  if (!cat) return <p className="muted">Loading packs…</p>;

  const counts: Record<string, number> = {};
  cat.packs.forEach((p) => (counts[p.collection] = (counts[p.collection] || 0) + 1));
  const totalBadges = cat.packs.reduce((n, p) => n + (p.badges || 0), 0);
  const creators = new Set(cat.packs.map((p) => p.creator)).size;
  const q = gallery.q.trim().toLowerCase();
  const by: Record<string, (a: CatalogPack, b: CatalogPack) => number> = {
    popular: (a, b) => (b.popularity || 0) - (a.popularity || 0),
    most: (a, b) => b.badges - a.badges,
    fewest: (a, b) => a.badges - b.badges,
    az: (a, b) => a.name.localeCompare(b.name),
  };
  const list = cat.packs
    .filter(
      (p) =>
        (!favOnly || favorites.has(p.url)) &&
        (!gallery.collection || p.collection === gallery.collection) &&
        (!gallery.type || (gallery.type === "animated" ? p.animated : gallery.type === "light" ? p.bg === "light" : p.kind === gallery.type)) &&
        (!q || [p.name, p.creator, p.note, colName[p.collection], (p.groupNames || []).join(" ")].join(" ").toLowerCase().includes(q)),
    )
    .sort(by[gallery.sort]);

  const searchBox = (cls: string, hero: boolean) => (
    <label className={cls}>
      <Icon name="search" />
      <input ref={hero ? heroSearch : undefined} className={hero ? undefined : "field"} type="search" placeholder="Search packs, creators, styles…"
        value={gallery.q} onChange={(e) => set("q", e.target.value)} aria-label="Search" aria-keyshortcuts={hero ? "/" : undefined} />
      {hero && <kbd className="hero-kbd" aria-hidden="true">/</kbd>}
    </label>
  );

  return (
    <>
      {favOnly ? (
        <div className="phead">
          <div className="grow">
            <h1>Favorites</h1>
            <p>Packs you starred. Star more from the full list.</p>
          </div>
        </div>
      ) : (
        <>
          <section className="hero">
            <div className="hero-grid" aria-hidden="true" />
            <div className="hero-glow a" aria-hidden="true" />
            <div className="hero-glow b" aria-hidden="true" />
            <div className="hero-inner">
              <div className="hero-copy">
                <span className="hero-pill"><span><Icon name="packs" /></span>Badge packs for Silo</span>
                <h1>Every badge pack, ready for <span className="grad-text">Silo.</span></h1>
                <p>Every Nuvio badge pack in one place. Test them on real release names, then send your pick to Silo.</p>
                {searchBox("hero-search", true)}
                <div className="hero-quick">
                  <span>Jump to</span>
                  {QUICK.map(([v, label]) => (
                    <button key={v} className={"chip" + (gallery.type === v ? " on" : "")} aria-pressed={gallery.type === v} onClick={() => set("type", gallery.type === v ? "" : v)}>
                      {label}
                    </button>
                  ))}
                  <a className="chip" href="#/studio">Make your own</a>
                </div>
              </div>
              <div className="hero-card">
                <div className="hero-card-bar" aria-hidden="true"><i /><i /><i /><span>nuviobadges.com · catalog</span></div>
                <div className="hero-code" role="group" aria-label="Catalog">
                  <div><span className="k">catalog</span> {"{"}</div>
                  <div className="in"><span className="p">packs</span>: <b>{cat.packs.length}</b>;</div>
                  <div className="in"><span className="p">badges</span>: <b>{totalBadges.toLocaleString()}</b>;</div>
                  <div className="in"><span className="p">creators</span>: <b>{creators}</b>;</div>
                  <div className="in"><span className="p">collections</span>: <b>{(cat.collections || []).length}</b>;</div>
                  <div>{"}"}</div>
                </div>
                <a className="hero-card-link" href="#/servers">
                  <span><Icon name="link" />Send a pack to your Silo server</span>
                  <span aria-hidden="true">→</span>
                </a>
              </div>
            </div>
          </section>
          {!me.user && <QuickStart />}
          <div className="sec-head">
            <div>
              <div className="eyebrow">Browse</div>
              <h2>All packs</h2>
            </div>
          </div>
        </>
      )}
      <div className="toolbar">
        <div className="chips" role="tablist" aria-label="Source">
          <button className={"chip" + (gallery.collection ? "" : " on")} onClick={() => set("collection", "")}>
            All<i>{cat.packs.length}</i>
          </button>
          {(cat.collections || []).map((c) => (
            <button key={c.id} className={"chip" + (gallery.collection === c.id ? " on" : "")} onClick={() => set("collection", c.id)}>
              {c.name}<i>{counts[c.id] || 0}</i>
            </button>
          ))}
        </div>
        <div className="toolrow">
          {favOnly && searchBox("search", false)}
          <select className="field" value={gallery.type} onChange={(e) => set("type", e.target.value)} aria-label="Type">
            <option value="">All types</option>
            <option value="image">Image badges</option>
            <option value="mixed">Image + text</option>
            <option value="animated">Animated</option>
            <option value="light">For light screens</option>
          </select>
          <select className="field" value={gallery.sort} onChange={(e) => set("sort", e.target.value)} aria-label="Sort">
            <option value="popular">Most popular</option>
            <option value="most">Most badges</option>
            <option value="fewest">Fewest badges</option>
            <option value="az">A – Z</option>
          </select>
          <div className="seg" role="group" aria-label="Preview background">
            {(["auto", "dark", "light"] as BgMode[]).map((b) => (
              <button key={b} className={gallery.bg === b ? "on" : ""} aria-pressed={gallery.bg === b} onClick={() => set("bg", b)}>
                {b[0].toUpperCase() + b.slice(1)}
              </button>
            ))}
          </div>
          <span className="count">{list.length} pack{list.length === 1 ? "" : "s"}</span>
        </div>
      </div>
      <div className="grid">
        {list.length ? (
          list.map((p) => (
            <PackCard key={p.url} p={p} colName={colName} fav={favorites.has(p.url)} onStar={() => toggleFavorite(p.url)}
              onCopy={() => copyText(p.url, toast, "Badge URL copied.")} onApply={() => apply({ pack: { url: p.url, name: p.name } })} />
          ))
        ) : (
          <div className="empty">
            {favOnly ? me.user ? "No favorites yet. Press the star on a pack to add it." : <><a href="#/signin">Sign in</a> to keep favorites.</> : "No pack matches."}
          </div>
        )}
      </div>
      {!favOnly && (
        <section className="cta" aria-label="Help">
          <span className="itile grad"><Icon name="help" /></span>
          <div className="cta-copy">
            <h2>Still stuck?</h2>
            <p>Read the guide, or open an issue on GitHub and get a hand.</p>
          </div>
          <div className="cta-btns">
            <a className="btn" href={GUIDE} target="_blank" rel="noopener">Read the guide</a>
            <a className="btn primary" href="https://github.com/LukeSkywalker68/BadgARR/issues/new" target="_blank" rel="noopener">Open an issue</a>
          </div>
        </section>
      )}
      {element}
    </>
  );
}

const GUIDE = "https://github.com/LukeSkywalker68/BadgARR/blob/main/docs/guide.md";

/** Type filters the hero offers as one-press shortcuts. */
const QUICK: [string, string][] = [
  ["animated", "Animated"],
  ["light", "Light screens"],
  ["mixed", "Image + text"],
];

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

function PackCard({ p, colName, fav, onStar, onCopy, onApply }: {
  p: CatalogPack; colName: Record<string, string>; fav: boolean; onStar: () => void; onCopy: () => void; onApply: () => void;
}) {
  const groups = p.groups || (p.groupNames || []).length;
  const link = "#/pack/" + encodeURIComponent(p.url);
  return (
    <article className="card">
      <button className={"screen" + (isLight(p) ? " light" : "")} onClick={() => (location.hash = link)} aria-label={"Open " + p.name}>
        {(p.preview || []).length ? (
          p.preview!.map((x, i) => <img key={i} className="bimg" loading="lazy" src={x.i} alt={x.n} title={x.n} />)
        ) : (
          <span className="none">No preview</span>
        )}
        {p.animated && <span className="flag">Animated</span>}
      </button>
      <div className="cbody">
        <div className="chead">
          <h3 title={p.name}><a href={link}>{p.name}</a></h3>
          <button className={"star" + (fav ? " on" : "")} onClick={onStar} title={fav ? "Remove from favorites" : "Add to favorites"} aria-label="Favorite" aria-pressed={fav}>
            <Icon name="star" />
          </button>
        </div>
        <div className="meta">
          <span>by <b>{p.creator || "unknown"}</b></span>
          <span className="dot">{p.badges} badges</span>
          {groups ? <span className="dot">{groups} groups</span> : null}
        </div>
        <div className="tags">
          {p.collection && <span className="tag">{colName[p.collection] || p.collection}</span>}
          {p.kind === "mixed" && <span className="tag">Image + text</span>}
          {p.bg === "light" && <span className="tag">Light screens</span>}
        </div>
        <div className="note" title={p.note || ""}>{p.note || " "}</div>
        <button className="url" title={"Click to copy: " + p.url} onClick={onCopy}>
          <span>{p.url.replace(/^https?:\/\//, "")}</span>
          <Icon name="copy" />
        </button>
        <div className="actions">
          <a className="btn" href={link}>Preview &amp; edit</a>
          <button className="btn primary" onClick={onApply}>Apply</button>
        </div>
      </div>
    </article>
  );
}
