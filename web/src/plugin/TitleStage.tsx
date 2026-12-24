import { useEffect, useState, type ReactNode } from "react";
import { makeApi, errText } from "../shared/api";
import { AppScreen, Stage, useWidth, WebScreen, type Layout, type PageText } from "../shared/Devices";
import type { Title } from "./types";

// "How your titles look": one of this Silo's titles as a poster, in the web
// player on a laptop, and in Silo's apps on a phone and a TV.

const api = makeApi();

type View = "all" | "poster" | "web" | "phone" | "tv";
const VIEWS: [View, string][] = [["all", "All"], ["poster", "Poster"], ["web", "Web player"], ["phone", "Phone"], ["tv", "TV"]];

const LAYOUTS: Record<View, Layout> = {
  all: { w: 1040, h: 540, places: { web: { x: 146, y: 32, w: 704 }, poster: { x: 24, y: 232, w: 186, at: "front" }, phone: { x: 838, y: 100, w: 190, at: "front" } } },
  poster: { w: 1040, h: 560, places: { web: { x: 60, y: 70, w: 560, at: "back" }, phone: { x: 790, y: 130, w: 176, at: "back" }, poster: { x: 354, y: 32, w: 330, at: "front" } } },
  web: { w: 1040, h: 560, places: { poster: { x: 6, y: 262, w: 150, at: "back" }, phone: { x: 896, y: 190, w: 150, at: "back" }, web: { x: 124, y: 26, w: 792, at: "front" } } },
  phone: { w: 1040, h: 560, places: { web: { x: 40, y: 80, w: 540, at: "back" }, poster: { x: 740, y: 150, w: 190, at: "back" }, phone: { x: 392, y: 14, w: 256, at: "front" } } },
  tv: { w: 1040, h: 560, places: { poster: { x: 18, y: 262, w: 160, at: "back" }, phone: { x: 884, y: 176, w: 156, at: "back" }, tv: { x: 122, y: 24, w: 800, at: "front" } } },
};
// On a narrow page a phone and a TV stand alone; the poster and the web
// player's badges are shown by themselves, large enough to read.
const SMALL: Partial<Record<View, Layout>> = {
  phone: { w: 360, h: 430, places: { phone: { x: 82, y: 12, w: 196, at: "front" } } },
  tv: { w: 360, h: 290, places: { tv: { x: 8, y: 34, w: 344, at: "front" } } },
};
const NARROW = 620;

type AppPictures = { on: boolean; pictures?: { phone?: string; tv?: string } };
type Got = { id: number; pics?: AppPictures; err?: string };
const NONE: Got = { id: -1 };

/** useAppPictures asks for the pictures Silo's apps show for a title's logo; BadgARR draws them. */
function useAppPictures(title: Title) {
  const [got, setGot] = useState<Got>({ id: -1 });
  const want = !!title.player?.icons.app;
  useEffect(() => {
    if (!want) return;
    let live = true;
    // As a number: whatever an answer says, the address stays this one.
    api.get<AppPictures>("api/app-pictures/" + Number(title.id)).then(
      (pics) => live && setGot({ id: title.id, pics }),
      (e) => live && setGot({ id: title.id, err: errText(e) }),
    );
    return () => {
      live = false;
    };
  }, [title.id, want]);
  return got.id === title.id ? got : NONE;
}

function runtimeText(min?: number) {
  if (!min) return "";
  const h = Math.floor(min / 60), m = Math.round(min % 60);
  return [h && `${h}h`, m && `${m}m`].filter(Boolean).join(" ");
}

export function TitleStage({ title, label, poster, player, shuffle }: { title: Title; label: string; poster: ReactNode; player: ReactNode; shuffle: ReactNode }) {
  const [view, setView] = useState<View>("all");
  const [box, width] = useWidth();
  const { pics, err } = useAppPictures(title);
  const series = title.kind !== "movie";
  const text: PageText = {
    name: title.kind === "episode" && title.series ? title.series : title.title,
    meta: [runtimeText(title.runtime), title.genres?.slice(0, 3).join(", ")].filter(Boolean).join(" · "),
    overview: title.overview || "",
  };
  const art = title.backdrop ? { src: title.backdrop } : { src: title.image, blur: true };
  const app = (kind: "phone" | "tv") => {
    const drawn = pics?.pictures?.[kind];
    // Silo's own page says the year and the age rating in words.
    return <AppScreen kind={kind} art={art} picture={drawn || title.logo} text={text} facts={drawn ? undefined : [title.year, title.rating].filter(Boolean).join(" · ")} />;
  };
  const screens = {
    web: <WebScreen art={art} poster={<img src={title.image} alt="" />} picture={title.logo} text={text} context={[series ? "Series" : "Movie", title.studio].filter(Boolean).join(" · ")}>{player}</WebScreen>,
    tv: app("tv"),
    poster,
    phone: app("phone"),
  };
  const layout = width < NARROW ? SMALL[view] : LAYOUTS[view];
  return (
    <div ref={box}>
      <div className="ri-look" style={{ marginBottom: 12 }}>
        <div className="seg" role="group" aria-label="Preview">
          {VIEWS.map(([id, name]) => <button key={id} className={view === id ? "on" : ""} aria-pressed={view === id} onClick={() => setView(id)}>{name}</button>)}
        </div>
        {shuffle}
      </div>
      {width > 0 && (layout ? (
        <Stage layout={layout} width={width} label={`${label} in Silo: ${VIEWS.find(([id]) => id === view)![1].toLowerCase()}`} screens={screens} />
      ) : (
        <div className="pflat">
          {view !== "web" && poster}
          {view !== "poster" && player}
        </div>
      ))}
      <p className="muted small" style={{ margin: "10px 0 0" }}><b>{label}</b>, a title from your Silo. <Look title={title} err={err} /></p>
    </div>
  );
}

/** Look says whose choices the preview shows, and where they show in Silo. */
function Look({ title, err }: { title: Title; err?: string }) {
  if (!title.player) return <>The usual look: BadgARR did not say which one you chose. It needs the BadgARR website of this plug-in's version.</>;
  return (
    <>
      The look you chose under <b>Rating Icons</b> on BadgARR{title.player.saved ? "" : " (not saved there yet: these are the defaults)"}. It shows in Silo's web player when you
      open it through BadgARR or with BadgARR's add-on{title.player.icons.app && !err ? ", and in Silo's apps when they connect to BadgARR's Silo address." : "."}
      {!title.player.icons.app && <> Badges in Silo's apps are off there, so the phone and the TV show Silo's own page.</>}
      {err && <> The phone and the TV show Silo's own page: {err}</>}
    </>
  );
}
