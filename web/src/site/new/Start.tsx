import { useState, type ReactNode, type RefObject } from "react";
import { Icon } from "../../shared/icons";
import { Carousel, GUIDE, QuickStart, useShowcase } from "../Showcase";
import { useApp } from "../state";
import type { Catalog, CatalogPack } from "../types";
import { backFor } from "./films";
import { PackTile, packLink, saying, Shelf, useFilms } from "./tiles";

const ROW = 14; // packs in a row before "See all"

export type Filters = { q: string; collection: string; type: string; sort: string; bg: string };

/** Start is the new design's packs page: a pack with its picture on top,
 * then the packs in rows, as a streaming site shows films. A search or a
 * filter turns the rows into one grid; favorites are always one. */
export function Start({ cat, list, favOnly, filters, set, search, onApply, empty }: {
  cat: Catalog; list: CatalogPack[]; favOnly: boolean; filters: Filters; set: (k: keyof Filters, v: string) => void;
  search: RefObject<HTMLInputElement | null>; onApply: (p: CatalogPack) => void; empty: ReactNode;
}) {
  const { me, favorites, toggleFavorite } = useApp();
  const films = useFilms();
  const [all, setAll] = useState(false);
  const tile = (p: CatalogPack, i: number) => <PackTile key={p.url} p={p} film={films[i % films.length]} fav={favorites.has(p.url)} onStar={() => toggleFavorite(p.url)} />;
  const popular = [...cat.packs].sort((a, b) => (b.popularity || 0) - (a.popularity || 0));
  const filtered = !!(filters.q.trim() || filters.collection || filters.type || filters.sort !== "popular");
  const grid = favOnly || all || filtered;
  const toRows = () => {
    setAll(false);
    set("q", "");
    set("collection", "");
    set("type", "");
    set("sort", "popular");
  };
  const collections = (cat.collections || []).map((c) => ({ ...c, packs: popular.filter((p) => p.collection === c.id) })).filter((c) => c.packs.length);
  const field = (
    <label className="n-find">
      <Icon name="search" />
      <input id="pack-search" ref={search} type="search" placeholder={`Search ${cat.packs.length} packs`} value={filters.q} onChange={(e) => set("q", e.target.value)} aria-label="Search packs" aria-keyshortcuts="/" />
    </label>
  );
  if (favOnly && !favorites.size) return <><header className="n-hd"><h1>Favorites</h1></header><div className="empty">{empty}</div></>;
  return (
    <>
      {favOnly ? (
        <header className="n-hd"><h1>Favorites</h1></header>
      ) : (
        <Billboard packs={cat.packs} onApply={onApply} />
      )}
      <div className="n-tools">
        <h2>{favOnly ? `${list.length} pack${list.length === 1 ? "" : "s"} you starred` : grid ? `${list.length} pack${list.length === 1 ? "" : "s"}` : "Popular packs"}</h2>
        {field}
        {!favOnly && <button className="btn" onClick={grid ? toRows : () => setAll(true)}>{grid ? "Back to rows" : "Show all"}</button>}
      </div>
      {grid ? (
        <>
          <div className="n-filters">
            <div className="chips" role="group" aria-label="Collection">
              <button className={"chip" + (filters.collection ? "" : " on")} aria-pressed={!filters.collection} onClick={() => set("collection", "")}>All</button>
              {collections.map((c) => (
                <button key={c.id} className={"chip" + (filters.collection === c.id ? " on" : "")} aria-pressed={filters.collection === c.id} onClick={() => set("collection", c.id)}>
                  {c.name}<i>{c.packs.length}</i>
                </button>
              ))}
            </div>
            <select className="field" value={filters.type} onChange={(e) => set("type", e.target.value)} aria-label="Type">
              <option value="">All types</option>
              <option value="image">Image badges</option>
              <option value="mixed">Image + text</option>
              <option value="animated">Animated</option>
              <option value="light">For light screens</option>
            </select>
            <select className="field" value={filters.sort} onChange={(e) => set("sort", e.target.value)} aria-label="Sort">
              <option value="popular">Most popular</option>
              <option value="most">Most badges</option>
              <option value="fewest">Fewest badges</option>
              <option value="az">A – Z</option>
            </select>
          </div>
          <div className="n-grid">{list.length ? list.map(tile) : <div className="empty">{empty}</div>}</div>
        </>
      ) : (
        <>
          <Shelf>{popular.slice(0, ROW).map(tile)}</Shelf>
          {!me.user && <QuickStart />}
          {collections.map((c, n) => (
            <Shelf key={c.id} title={c.name} more={c.packs.length > 6 && <button className="n-more" onClick={() => (set("collection", c.id), search.current?.scrollIntoView({ block: "center" }))}>See all {c.packs.length}</button>}>
              {c.packs.slice(0, ROW).map((p, i) => tile(p, i + n * 3 + 2))}
            </Shelf>
          ))}
        </>
      )}
      {!favOnly && (
        <section className="n-help" aria-label="Help">
          <p><b>Still stuck?</b> Read the guide, or open an issue on GitHub and get a hand.</p>
          <a className="btn" href={GUIDE} target="_blank" rel="noopener">Read the guide</a>
          <a className="btn" href="https://github.com/LukeSkywalker68/BadgARR/issues/new" target="_blank" rel="noopener">Open an issue</a>
        </section>
      )}
    </>
  );
}

/** Billboard shows one popular pack after another, big, with its badges on
 * posters that turn. */
function Billboard({ packs, onApply }: { packs: CatalogPack[]; onApply: (p: CatalogPack) => void }) {
  const { favorites, toggleFavorite } = useApp();
  const show = useShowcase(packs);
  const still = !!globalThis.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
  const [turning, setTurning] = useState(!still);
  const { pack, featured, idx, setIdx, setPaused, fromSilo } = show;
  if (!pack) return null;
  const back = backFor(pack.url), fav = favorites.has(pack.url);
  return (
    <section className="n-bill n-full" aria-label="Popular packs" onMouseEnter={() => setPaused(true)} onMouseLeave={() => setPaused(!turning)} onFocus={() => setPaused(true)} onBlur={() => setPaused(!turning)}>
      <div className="n-back" key={pack.url} aria-hidden="true" style={{ backgroundImage: `url("${back.src}")`, backgroundPosition: back.at }} />
      <div className="n-bill-in">
        <div className="n-bt">
          <h1>{pack.name}</h1>
          <p>{pack.note ? pack.note + ". " : ""}{pack.badges} badges by {pack.creator || "unknown"}, ready for your Silo posters.</p>
          <div className={"n-strip" + (pack.bg === "light" ? " light" : "")}>{saying(pack).map((b) => <img key={b.i} src={b.i} alt={b.n} />)}</div>
          <div className="n-btns">
            <button className="btn primary lg" onClick={() => onApply(pack)}><Icon name="sync" />Apply to Silo</button>
            <a className="btn lg" href={packLink(pack)}>See it on {fromSilo ? "my" : "more"} posters</a>
            <button className={"btn lg n-fav" + (fav ? " on" : "")} aria-pressed={fav} aria-label={"Favorite " + pack.name} title={fav ? "Remove from favorites" : "Add to favorites"} onClick={() => toggleFavorite(pack.url)}><Icon name="star" /></button>
          </div>
          <div className="n-dots" role="group" aria-label="Popular packs">
            {featured.map((p, i) => <button key={p.url} className={i === idx ? "on" : ""} aria-label={"Show " + p.name} aria-pressed={i === idx} onClick={() => setIdx(i)} />)}
            <button className="n-play" aria-label={turning ? "Stop the pictures" : "Let the pictures change"} title={turning ? "Stop the pictures" : "Let the pictures change"}
              onClick={() => (setPaused(turning), setTurning(!turning))}>
              <svg viewBox="0 0 24 24" aria-hidden="true">{turning ? <path d="M8 5v14M16 5v14" /> : <path d="M8 5.5v13L18.5 12z" />}</svg>
            </button>
          </div>
        </div>
        <Carousel show={show} turning={turning} />
      </div>
    </section>
  );
}
