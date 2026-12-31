import { useEffect, useRef, useState, type ReactNode } from "react";
import { Icon } from "../../shared/icons";
import { Poster } from "../../shared/Poster";
import { fallback } from "../art";
import { usePosters } from "../posters";
import { cardBadges, loadMatches, mixed, toItem, useCardLook, useMarks, type Matched } from "../Showcase";
import type { CatalogPack, PosterItem } from "../types";

/** packLink is a pack's page. */
export const packLink = (p: { url: string }) => "#/pack/" + encodeURIComponent(p.url);

/** useFilms lists the posters the packs are shown on: the user's own from
 * Silo, filled up with the drawn ones when Silo sent only a few; none until
 * the user's own are there. */
export function useFilms(): PosterItem[] {
  const { silo, samples } = usePosters();
  const own = mixed(silo.filter((p) => p.image));
  return own.length >= 6 ? own : [...own, ...samples];
}

// The badges of a pack's preview that say the most on a poster: resolution
// and HDR on the left, source and sound on the right.
const SAYS = [/^(8k|4k|2160p?)\b/i, /dolby vision|^dv\b|hdr/i, /remux|blu-?ray|web-?dl/i, /atmos|dts|truehd/i];

/** badgesOn picks four of a pack's preview badges for a poster. */
export function badgesOn(p: CatalogPack) {
  const left = [...(p.preview || [])];
  return SAYS.map((says) => {
    const i = left.findIndex((b) => says.test(b.n));
    return left.splice(i < 0 ? 0 : i, 1)[0];
  }).filter(Boolean);
}

/** saying lists the badges beside a pack's name: those four and its channels. */
export function saying(p: CatalogPack) {
  const four = badgesOn(p), more = (p.preview || []).find((b) => /^[57]\.1/.test(b.n));
  return more && !four.includes(more) ? [...four, more] : four;
}

/** PackTile is a pack as a film: a poster that wears its badges. Until there is a film, a plain card does. */
export function PackTile({ p, film, fav, onStar }: { p: CatalogPack; film?: PosterItem; fav: boolean; onStar: () => void }) {
  const [res, hdr, src, sound] = badgesOn(p);
  const img = (b?: { i: string; n: string }) => b && <img key={b.i} src={b.i} alt={b.n} loading="lazy" onError={fallback(b.i)} />;
  return (
    <article className="n-tile">
      <a className={"n-poster" + (p.bg === "light" ? " light" : "") + (film ? "" : " wait")} href={packLink(p)} tabIndex={-1} aria-hidden="true">
        {film?.image && <img className="n-film" src={film.image} alt="" loading="lazy" referrerPolicy="no-referrer" />}
        <span className="n-on"><span>{img(res)}{img(hdr)}</span><span>{img(src)}{img(sound)}</span></span>
        {p.animated && <span className="n-flag">Animated</span>}
      </a>
      <button className={"n-star" + (fav ? " on" : "")} onClick={onStar} aria-pressed={fav} aria-label={"Favorite " + p.name} title={fav ? "Remove from favorites" : "Add to favorites"}>
        <Icon name="star" />
      </button>
      <a className="n-name" href={packLink(p)}>{p.name}</a>
      <span className="n-by">{p.badges} badges by {p.creator || "unknown"}</span>
    </article>
  );
}

/** Shelf is a row that scrolls sideways, with arrows for a mouse. */
export function Shelf({ title, more, children }: { title?: string; more?: ReactNode; children: ReactNode }) {
  const row = useRef<HTMLDivElement>(null);
  const [ends, setEnds] = useState({ left: true, right: true });
  useEffect(() => {
    const el = row.current;
    if (!el) return;
    const read = () => setEnds({ left: el.scrollLeft < 8, right: el.scrollLeft + el.clientWidth > el.scrollWidth - 8 });
    const watch = new ResizeObserver(read);
    watch.observe(el);
    el.addEventListener("scroll", read, { passive: true });
    return () => {
      watch.disconnect();
      el.removeEventListener("scroll", read);
    };
  }, [children]);
  const go = (by: number) => row.current?.scrollBy({ left: by * row.current.clientWidth * 0.8, behavior: "smooth" });
  return (
    <section className="n-shelf">
      {title && <header><h2>{title}</h2>{more}</header>}
      <div className="n-rail">
        <div className="n-row" ref={row}>{children}</div>
        {!ends.left && <button className="n-go left" onClick={() => go(-1)} aria-label="Back">‹</button>}
        {!ends.right && <button className="n-go right" onClick={() => go(1)} aria-label="Forward">›</button>}
      </div>
    </section>
  );
}

/** FilmRow shows one pack on up to eight titles, each with the badges its
 * own file gets, and lets one be picked. */
export function FilmRow({ url, films, pick, onPick }: { url: string; films: PosterItem[]; pick: string; onPick: (id: string) => void }) {
  const items = films.slice(0, 8).map(toItem);
  const key = url + "\n" + items.map((i) => i.fileName).join("\n");
  const [data, setData] = useState<Matched | undefined>();
  const marks = useMarks();
  const look = useCardLook();
  useEffect(() => {
    let live = true;
    setData(undefined);
    if (items.length) loadMatches(url, items.map((i) => i.fileName)).then((d) => live && setData(d), () => undefined);
    return () => {
      live = false;
    };
    // key names the pack and the titles.
  }, [key]);
  if (!items.length) return <>{Array.from({ length: 8 }, (_, n) => <span key={n} className="n-pick" aria-hidden="true"><Poster width={178} badges={[]} wait /><span>&nbsp;</span></span>)}</>;
  return (
    <>
      {items.map((it, n) => (
        <button key={it.id} className={"n-pick" + (pick === it.id ? " on" : "")} aria-pressed={pick === it.id} onClick={() => onPick(it.id)} title={it.fileName}>
          <Poster width={178} image={it.image} title={it.title} level={0.85} scores={1.2} badges={cardBadges(look === undefined ? undefined : data, n, it, marks, look || null)} />
          <span>{it.title}</span>
        </button>
      ))}
    </>
  );
}
