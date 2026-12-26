import { useEffect, useMemo, useState } from "react";
import { Stage, useWidth, WebScreen, type Layout, type PageText } from "../shared/Devices";
import { PlayerPage, SOURCES, TitleBadges, type PlayerTitle } from "../shared/player";
import { Poster } from "../shared/Poster";
import { posterScore, type SiloStyle } from "../shared/siloStyle";
import northernLights from "../assets/preview/northern-lights.svg";
import paperMoon from "../assets/preview/paper-moon.svg";
import type { AgeMarkPic } from "./ageRatings";
import { artSrc, fallback, useArtRedraw } from "./art";
import { byTarget, iconPosterBadges, posterBadgesOf, shownOf } from "./profileKit";
import { api } from "./state";
import type { Assignment, Kit, Profile, ProfileSummary, RatingIcons, Server } from "./types";

// The made-up titles of the Rating Icons page, with the badge images of the
// user's own profile.

/** The drawn artwork, with what must stay in view of it. */
type Artwork = { src: string; focus?: string };
const LIGHTS: Artwork = { src: northernLights };
const MOON: Artwork = { src: paperMoon, focus: "76% 50%" };

type SampleTitle = PlayerTitle & { art: Artwork; text: PageText; context: string; runtime: number };

/** Two made-up films: one well liked, one not, each score on its site's own scale. */
const SAMPLES: SampleTitle[] = [
  {
    title: "Northern Lights (2025)", rank: 43, popular: [13, -4], streaming: [28, -2], voted: [6, 2],
    scores: { imdb: 8.5, tmdb: 82, rt_critic: 93, rt_audience: 95, metacritic: 84, letterboxd: 4.2, trakt: 86, tvdb: 8.4, rogerebert: 3.5 },
    votes: { imdb: 412000, tmdb: 3900, rt_critic: 286, rt_audience: 2500, metacritic: 52, letterboxd: 304400, trakt: 1800 },
    art: LIGHTS, context: "Movie · North Films", runtime: 124,
    text: { name: "Northern Lights", meta: "2h 4m · Adventure, Mystery", overview: "When the lights go out over a mountain town, a radio operator follows the last signal into the snow." },
  },
  {
    title: "Paper Moon Club (2025)",
    scores: { imdb: 5.1, tmdb: 56, rt_critic: 38, rt_audience: 49, metacritic: 41, letterboxd: 2.3, trakt: 54, tvdb: 5.6, rogerebert: 1.5 },
    votes: { imdb: 18300, tmdb: 392, rt_critic: 61, rt_audience: 1000, metacritic: 21, letterboxd: 9100, trakt: 240 },
    art: MOON, context: "Movie · Lantern Street", runtime: 124,
    text: { name: "Paper Moon Club", meta: "2h 4m · Comedy", overview: "Four friends reopen a rooftop theatre and find that the moon in its old scenery has started to glow." },
  },
];

/** The made-up film and series of the apps' preview (sampleTitle in apppreview.go draws their logos). */
export const APP_SAMPLES: Record<"movie" | "series", { art: Artwork; text: PageText }> = {
  movie: SAMPLES[0],
  series: {
    art: MOON,
    text: { name: "Paper Moon", meta: "52m · Drama, Fantasy", overview: "Each night a lamplighter hangs the moon above the old harbour. One evening it does not want to come down." },
  },
};

// Values a 4K movie would show, badge by badge (the first that the profile
// has an image for).
const PREVIEW_ROW: [string, RegExp][][] = [
  [["resolution_hdr_audio", /^2160p/i], ["resolution_hdr", /^2160p/i], ["resolution", /^2160p$/i], ["resolution", /./]],
  [["hdr", /^dv$/i], ["hdr", /./]],
  [["audio", /atmos/i], ["audio", /./]],
  [["audio_channels", /^(5|7)\.1$/], ["audio_channels", /./]],
  [["video_codec", /hevc|h\.?265/i], ["video_codec", /./]],
  [["container", /^mkv$/i], ["container", /./]],
];

/** useOwnProfile is the profile of the user's first Silo server, else their
 * newest one: the previews show its images. null without one. */
export function useOwnProfile(): Profile | null {
  const [profile, setProfile] = useState<Profile | null>(null);
  useEffect(() => {
    let live = true;
    (async () => {
      const { servers } = await api.get<{ servers: Server[] }>("/api/servers");
      let id = servers.find((s) => s.profileId)?.profileId;
      if (!id) id = (await api.get<{ profiles: ProfileSummary[] }>("/api/profiles")).profiles[0]?.id;
      const p = id && (await api.get<Profile>("/api/profiles/" + encodeURIComponent(id)));
      if (live && p) setProfile(p);
    })().catch(() => {
      /* drawn samples instead */
    });
    return () => {
      live = false;
    };
  }, []);
  return profile;
}

const pickOf = (as: Assignment[], badge: string, want: RegExp) => as.find((a) => a.target.startsWith(badge + "|") && want.test(a.target.slice(badge.length + 1)));

/** titleRow is the title page's row of badge images, as the web player's. */
function titleRow(p: Profile): Assignment[] {
  const row: Assignment[] = [];
  for (const choices of PREVIEW_ROW) {
    const a = choices.map(([b, w]) => pickOf(p.data.assignments, b, w)).find(Boolean);
    // A combined badge stands for its parts, as in the web player.
    const first = row[0]?.target || "";
    if (a && !(a.target.startsWith("hdr|") && first.startsWith("resolution_hdr")) && !(a.target.startsWith("audio|") && first.startsWith("resolution_hdr_audio|"))) row.push(a);
  }
  return row;
}

const WEB: Layout = { w: 858, h: 500, places: { web: { x: 88, y: 30, w: 712 }, poster: { x: 22, y: 212, w: 176, at: "front" } } };
const NARROW = 560; // below this a laptop's text would be too small to read

/** WebPreview is a made-up title's page in Silo's web player, with a poster
 * beside it: on a laptop, or on a narrow page the badges by themselves. */
export function WebPreview({ ri, dir, kit, own, low, mark, silo }: {
  ri: RatingIcons; dir: string; kit: Kit; own: Profile | null; low: boolean; mark?: AgeMarkPic; silo?: SiloStyle;
}) {
  const [box, width] = useWidth();
  useArtRedraw();
  const t = SAMPLES[low ? 1 : 0];
  const row = useMemo(() => (own ? titleRow(own) : []), [own]);
  const score = (badge: string) => {
    const s = SOURCES.find((x) => x.badge === badge);
    return s ? posterScore(badge, t.scores[s.id]) : undefined;
  };
  const badges = own
    ? posterBadgesOf({ ...shownOf(own, byTarget(own)), manageRatings: false }, kit, null, undefined, (badge) => PREVIEW_ROW.flat().map(([b, w]) => (b === badge ? pickOf(own.data.assignments, b, w) : undefined)).find(Boolean)?.target.slice(badge.length + 1))
    : [];
  const poster = <Poster width={185} title={t.text.name} cover={t.art} badges={[...badges.filter((b) => !ri.pageOnly?.includes(b.key)), ...iconPosterBadges(ri, dir, kit, score)]} level={own?.data.badgeSize || 1} silo={silo} />;
  // The title page badges, with the images of the user's own profile.
  const top = ri.titleBadges === "off" ? null : (
    <TitleBadges ri={ri} year={2025} rating="PG-13" mark={mark} runtime={t.runtime}>
      {row.length
        ? row.map((a) => <img key={a.target} src={artSrc(a, own!.data.look)} onError={fallback(a.imageData || a.imageURL)} alt={a.name} title={a.name} />)
        : ["4K", "Atmos", "5.1", "HEVC", "MKV"].map((x) => <span className="tb-chip" key={x}>{x}</span>)}
    </TitleBadges>
  );
  const page = <PlayerPage ri={ri} dir={dir} sample={t} top={top} />;
  return (
    <div ref={box}>
      {width >= NARROW ? (
        <Stage layout={WEB} width={width} label={`${t.text.name}, a made-up film, in Silo's web player on a laptop, and its poster`} screens={{
          web: <WebScreen art={t.art} poster={<Poster width={ri.bigPoster ? 268 : 184} title={t.text.name} cover={t.art} badges={[]} />} text={t.text} context={t.context} christmas={ri.christmas} big={ri.bigPoster}>{page}</WebScreen>,
          poster,
        }} />
      ) : width > 0 && (
        <div className="ri-preview"><div className="ri-rows">{page}</div><div className="ri-poster">{poster}</div></div>
      )}
    </div>
  );
}
