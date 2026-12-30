import { useEffect, useMemo, useRef, useState } from "react";
import { Icon } from "../../shared/icons";
import { copyText } from "../../shared/format";
import { useApp, useLoad } from "../state";
import { useApply } from "../apply";
import type { CatalogPack } from "../types";
import { GUIDE, PacksTop } from "../Showcase";
import { useDesign } from "../design";
import { Start } from "../new/Start";

export type BgMode = "auto" | "dark" | "light";
// The gallery's filters survive moving between pages.
const gallery = { q: "", collection: "", type: "", sort: "popular", bg: "auto" as BgMode };
export const galleryBg = () => gallery.bg;
export const isLight = (p?: CatalogPack | null) => gallery.bg === "light" || (gallery.bg === "auto" && !!p && p.bg === "light");

export function Gallery({ favOnly }: { favOnly: boolean }) {
  const { catalog, favorites, me, toggleFavorite, toast } = useApp();
  const { data: cat, error } = useLoad(catalog, []);
  const { apply, element } = useApply();
  const isNew = useDesign() === "new";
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

  const empty = favOnly ? me.user ? "No favorites yet. Press the star on a pack to add it." : <><a href="#/signin">Sign in</a> to keep favorites.</> : "No pack matches.";
  if (isNew)
    return (
      <>
        <Start cat={cat} list={list} favOnly={favOnly} filters={gallery} set={set} search={heroSearch} empty={empty} onApply={(p) => apply({ pack: { url: p.url, name: p.name } })} />
        {element}
      </>
    );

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
        <PacksTop packs={cat.packs} totalBadges={totalBadges} creators={creators} search={searchBox("hero-search", true)} />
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
            {empty}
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
