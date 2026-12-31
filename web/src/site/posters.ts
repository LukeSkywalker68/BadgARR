import { useEffect, useState } from "react";
import { ApiError } from "../shared/api";
import { useDesign } from "./design";
import { FILMS } from "./new/films";
import { api, useApp } from "./state";
import type { PosterItem } from "./types";

/** Built-in sample releases. The 4K movie's poster comes from TMDB's image
 * CDN; with TMDB_API_KEY set the others are looked up too. */
export const SAMPLES: PosterItem[] = [
  { id: "s-4k", kind: "movie", title: "Avengers: Endgame", year: 2019, fileName: "Avengers.Endgame.2019.2160p.UHD.BluRay.REMUX.DV.HDR10.TrueHD.Atmos.7.1-FraMeSToR",
    image: "https://image.tmdb.org/t/p/w342/jtDv3lCnST0fZRvdYFwR5CVwK2x.jpg" },
  { id: "s-ep", kind: "episode", title: "MobLand", series: "MobLand", season: 1, episode: 2, fileName: "MobLand.S01E02.1080p.NF.WEB-DL.DDP5.1.Atmos.H.264-NTb" },
  { id: "s-bd", kind: "movie", title: "Godzilla Minus One", year: 2023, fileName: "Godzilla.Minus.One.2023.1080p.BluRay.x264.DTS-HD.MA.5.1-GROUP" },
];

/** posterLabel names a poster: a movie with its year, an episode by its show, whose poster it has. */
export const posterLabel = (p: PosterItem) => (p.kind === "episode" && p.series ? p.series : `${p.title}${p.year ? ` (${p.year})` : ""}`);

// Looked-up posters: an answer (a poster, or none) is kept for the visit; a
// failure that may pass (too many lookups, server or network trouble) only
// for a short while.
const looked = new Map<string, { image: string | null; until: number }>();
const RETRY_AFTER = 60_000;
// No poster found, no title in the name, no poster service: asking again gives the same answer.
const settled = (e: unknown) => e instanceof ApiError && (e.status === 404 || e.status === 422 || e.status === 501);

/** lookupPoster finds a poster for a file name when the server has a poster
 * service; null when it has none or found nothing. */
export async function lookupPoster(fileName: string): Promise<string | null> {
  const hit = looked.get(fileName);
  if (hit && Date.now() < hit.until) return hit.image;
  let image: string | null = null, until = Infinity;
  try {
    image = (await api.get<{ image: string }>("/api/poster-lookup?q=" + encodeURIComponent(fileName))).image || null;
  } catch (e) {
    if (!settled(e)) until = Date.now() + RETRY_AFTER;
  }
  looked.set(fileName, { image, until });
  return image;
}

// The titles the user's Silo servers sent. The answer is kept for the visit,
// so the next page shows them at once; after a minute it asks again as well.
type Kept = { user: number; at: number; asked: Promise<PosterItem[]>; list?: PosterItem[]; pictures?: Promise<void>; ready?: boolean };
let kept: Kept | undefined;
const FRESH = 60_000;
const PATIENCE = 2500; // ms to wait for the pictures

/** pictures waits until the posters' pictures are there, so they show
 * together and not one by one; not for long, though. */
async function pictures(list: PosterItem[]) {
  const load = (src: string) => {
    const img = new Image();
    img.referrerPolicy = "no-referrer";
    img.src = src;
    return img.decode();
  };
  const all = Promise.allSettled(list.flatMap((p) => (p.image ? [load(p.image)] : [])));
  await Promise.race([all, new Promise((done) => setTimeout(done, PATIENCE))]);
}

/** askPosters asks for the user's titles, with whole for their pictures too,
 * unless it just did. A page that shows them asks before it has the rest. */
export function askPosters(user: number, whole: boolean): Kept {
  const had = kept?.user === user ? kept : undefined;
  let now = had;
  if (!now || Date.now() - now.at >= FRESH) {
    const next: Kept = { user, at: Date.now(), list: had?.list, ready: had?.ready, asked: api.get<{ posters: PosterItem[] }>("/api/posters").then((r) => r.posters) };
    next.asked.then((list) => (next.list = list), () => (next.at = 0));
    kept = next;
    now = next;
  }
  if (whole && !now.pictures) {
    const next = now;
    next.pictures = next.asked.then(pictures).then(() => {
      next.ready = true;
    });
    next.pictures.catch(() => undefined);
  }
  return now;
}

/** usePosters lists the posters the user's Silo servers sent, then the
 * samples (with looked-up posters when a poster service is set up). style is
 * how the newest server that said so draws its own poster badges. The new
 * design lists nothing until the user's own posters are there: samples that
 * give way to them a moment later look like a mistake. */
export function usePosters() {
  const { me } = useApp();
  const drawn = useDesign() === "new";
  const had = me.user && kept?.user === me.user.id ? kept : undefined;
  const [silo, setSilo] = useState<PosterItem[]>(had?.list || []);
  const [samples, setSamples] = useState<PosterItem[]>(SAMPLES);
  const [loaded, setLoaded] = useState(!me.user || !!(drawn ? had?.ready : had?.list));
  useEffect(() => {
    let live = true;
    // Signing out leaves no one's Silo titles on the page.
    if (!me.user) {
      kept = undefined;
      setSilo([]);
      setSamples(SAMPLES);
      setLoaded(true);
    }
    if (me.user) {
      const { asked, pictures: shown } = askPosters(me.user.id, drawn);
      const done = () => live && setLoaded(true);
      asked.then((list) => live && setSilo(list), () => undefined);
      (drawn && shown ? shown : asked).then(done, done);
    }
    if (me.user && me.posterLookup && !drawn)
      void Promise.all(SAMPLES.map(async (s) => (s.image ? s : { ...s, image: (await lookupPoster(s.fileName)) || undefined }))).then((l) => live && setSamples(l));
    return () => {
      live = false;
    };
  }, [me.user, me.posterLookup, drawn]);
  const style = silo.find((p) => p.style)?.style;
  if (drawn) return { silo: loaded ? silo : [], samples: loaded ? FILMS : [], style, loaded };
  // With posters from Silo, samples without a picture would only look blank.
  return { silo, samples: silo.length ? samples.filter((s) => s.image) : samples, style, loaded };
}
