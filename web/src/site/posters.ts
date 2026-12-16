import { useEffect, useState } from "react";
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

export const posterLabel = (p: PosterItem) =>
  p.kind === "episode" && p.series ? `${p.series}${p.season ? ` S${String(p.season).padStart(2, "0")}E${String(p.episode || 0).padStart(2, "0")}` : ""}` : `${p.title}${p.year ? ` (${p.year})` : ""}`;

const looked: Record<string, string | null> = {};

/** lookupPoster finds a poster for a file name when the server has a poster
 * service; null when it has none or found nothing. */
export async function lookupPoster(fileName: string): Promise<string | null> {
  if (fileName in looked) return looked[fileName];
  try {
    const r = await api.get<{ image: string }>("/api/poster-lookup?q=" + encodeURIComponent(fileName));
    looked[fileName] = r.image;
  } catch {
    looked[fileName] = null;
  }
  return looked[fileName];
}

/** usePosters lists the posters the user's Silo servers sent, then the
 * samples (with looked-up posters when a poster service is set up). */
export function usePosters() {
  const { me } = useApp();
  const [silo, setSilo] = useState<PosterItem[]>([]);
  const [samples, setSamples] = useState<PosterItem[]>(SAMPLES);
  const [loaded, setLoaded] = useState(!me.user);
  useEffect(() => {
    let live = true;
    if (me.user)
      api.get<{ posters: PosterItem[] }>("/api/posters").then(
        (r) => live && (setSilo(r.posters), setLoaded(true)),
        () => live && setLoaded(true),
      );
    if (me.user && me.posterLookup)
      Promise.all(SAMPLES.map(async (s) => (s.image ? s : { ...s, image: (await lookupPoster(s.fileName)) || undefined }))).then((l) => live && setSamples(l));
    return () => {
      live = false;
    };
  }, [me.user, me.posterLookup]);
  // With posters from Silo, samples without a picture would only look blank.
  return { silo, samples: silo.length ? samples.filter((s) => s.image) : samples, loaded };
}
