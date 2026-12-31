import { useEffect, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { Festive, Garland, isNewYear, PlayHat } from "./Festive";
import "./devices.css";

// A title's page as it looks on a laptop, a phone, a Mac and a TV: the
// previews on the Rating Icons page and on the plug-in's page in Silo. The
// devices are drawn, not pictures, so they stay sharp at every size.

export type DeviceKind = "tv" | "mac" | "web" | "phone" | "poster";

/** Each device's screen and its frame at the sides, in its own pixels. The
 * apps' are in the apps' units, in which a title's logo picture has its size
 * (internal/titlelogo, Layout); a poster is Silo's reference card. */
const SIZE: Record<DeviceKind, { w: number; h: number; frame: number }> = {
  tv: { w: 600, h: 338, frame: 8 }, mac: { w: 640, h: 400, frame: 15 }, web: { w: 1100, h: 600, frame: 14 },
  phone: { w: 390, h: 802, frame: 15 }, poster: { w: 185, h: 277.5, frame: 0 },
};

/** Place is where a device stands on the stage: its corner, its width, and whether it is in front or dimmed behind. */
export type Place = { x: number; y: number; w: number; at?: "front" | "back" };
export type Layout = { w: number; h: number; places: Partial<Record<DeviceKind, Place>> };

/** useWidth is an element's width, 0 until it is known. */
export function useWidth() {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const read = () => setWidth(el.clientWidth);
    read();
    const o = new ResizeObserver(read);
    o.observe(el);
    return () => o.disconnect();
  }, []);
  return [ref, width] as const;
}

/** Stage shows devices as a layout places them, scaled to the width there is. */
export function Stage({ layout, width, label, screens }: { layout: Layout; width: number; label: string; screens: Partial<Record<DeviceKind, ReactNode>> }) {
  const k = width / layout.w;
  // A device that leaves keeps its place while it fades.
  const last = useRef<Partial<Record<DeviceKind, Place>>>({});
  Object.assign(last.current, layout.places);
  return (
    <div className="stage" role="img" aria-label={label} style={{ height: layout.h * k }}>
      <div className="stage-in" style={{ width: layout.w, height: layout.h, transform: `scale(${k})` }}>
        {(Object.keys(screens) as DeviceKind[]).map((kind) => {
          const place = last.current[kind];
          return place && <Device key={kind} kind={kind} place={place} off={!layout.places[kind]}>{screens[kind]}</Device>;
        })}
      </div>
    </div>
  );
}

function Device({ kind, place, off, children }: { kind: DeviceKind; place: Place; off: boolean; children: ReactNode }) {
  const { w, h, frame } = SIZE[kind];
  const full = w + 2 * frame;
  const style: CSSProperties = { width: full, transform: `translate(${place.x}px, ${place.y}px) scale(${place.w / full})` };
  return (
    <div className={["dev", "is-" + kind, off ? "is-off" : "", place.at ? "is-" + place.at : ""].filter(Boolean).join(" ")} style={style}>
      {kind === "poster" ? children : (
        <>
          <div className="dev-body"><div className="dev-glass" style={{ width: w, height: h }}>{children}</div></div>
          {kind === "tv" && <div className="dev-feet"><i /><i /></div>}
          {(kind === "mac" || kind === "web") && <div className="dev-deck" />}
        </>
      )}
    </div>
  );
}

/** Backdrop is a title's artwork; blur makes one of its poster, and focus is
 * what stays in view where the picture is cut (a CSS object-position). */
export type Backdrop = { src?: string; blur?: boolean; focus?: string };
function Art({ src, blur, focus }: Backdrop) {
  const [failed, setFailed] = useState("");
  return src && failed !== src ? <img className={"scr-bg" + (blur ? " blur" : "")} src={src} alt="" style={{ objectPosition: focus }} onError={() => setFailed(src)} /> : null;
}

/** What Silo's pages say of a title beside the badges. */
export type PageText = { name: string; meta: string; overview: string };

/** AppScreen is a title's page in one of Silo's apps. picture is what the
 * app gets for the title's logo, from BadgARR or Silo; without one it shows
 * the name. facts are Silo's own words for what the picture doesn't show. */
export function AppScreen({ kind, art, picture, text, facts }: { kind: "phone" | "mac" | "tv"; art: Backdrop; picture?: string; text: PageText; facts?: string }) {
  const box = { phone: [337, 120], mac: [320, 110], tv: [325, 80] }[kind];
  const logo = (
    <div className="scr-logo" style={{ maxWidth: box[0] }}>
      {picture ? <img src={picture} alt="" style={{ maxWidth: box[0], maxHeight: box[1] }} /> : <span className="scr-name" style={{ fontSize: kind === "phone" ? 34 : kind === "mac" ? 36 : 30 }}>{text.name}</span>}
    </div>
  );
  const meta = <div className="scr-meta">{[facts, text.meta].filter(Boolean).join(" · ")}</div>;
  if (kind === "phone")
    return (
      <div className="scr is-phone" style={{ width: 390, height: 802 }}>
        <div className="scr-art"><Art {...art} /><div className="scr-shade" /></div>
        <span className="scr-isle" />
        <span className="scr-round" style={{ left: 14 }}>✕</span>
        <span className="scr-round" style={{ right: 14 }}>⋯</span>
        <div className="scr-in">
          {logo}
          {meta}
          <div className="scr-play">▶&ensp;Play</div>
          <div className="scr-acts">{["Favorite", "Watchlist", "Watched", "Download", "More"].map((x) => <span key={x}><i />{x}</span>)}</div>
          <p className="scr-text">{text.overview}</p>
        </div>
      </div>
    );
  const { w, h } = SIZE[kind];
  return (
    <div className={"scr is-" + kind} style={{ width: w, height: h }}>
      <Art {...art} />
      <div className="scr-shade" />
      {kind === "mac" && <Dots />}
      <div className="scr-in">
        {logo}
        {meta}
        <p className="scr-text">{text.overview}</p>
        <div className="scr-btns"><span>▶&ensp;Play</span><span>Trailer</span><span>Watchlist</span></div>
      </div>
    </div>
  );
}

const Dots = () => <span className="scr-dots"><i /><i /><i /></span>;

/** WebScreen is a title's page in Silo's web player, in a browser. The
 * badges and ratings (PlayerPage) are its children, at their real size;
 * christmas adds the lights and snow, or New Year's gold in its days, big makes room for the large poster. */
export function WebScreen({ art, poster, picture, text, context, christmas = false, big = false, children }: {
  art: Backdrop; poster: ReactNode; picture?: string; text: PageText; context: string; christmas?: boolean; big?: boolean; children: ReactNode;
}) {
  const party = christmas && isNewYear();
  const xmas = christmas && !party;
  return (
    <div className={"scr is-web" + (xmas ? " festive" : party ? " golden" : "") + (big ? " is-big" : "")} style={{ width: SIZE.web.w, height: SIZE.web.h }}>
      <Art {...art} />
      <div className="scr-shade" />
      <div className="scr-bar"><Dots /><b>silo.example.com</b></div>
      <div className="scr-poster">{poster}</div>
      <div className="scr-in">
        <div className="scr-ctx">{context}</div>
        {picture ? <div className="scr-logo"><img src={picture} alt="" /></div> : <div className="scr-name">{text.name}</div>}
        {children}
        <p className="scr-text">{text.overview}</p>
        <div className="scr-btns"><span>▶&ensp;Play{xmas && <PlayHat />}</span><span>✓ Mark Watched</span><span>♥</span></div>
      </div>
      {xmas && <Festive w={SIZE.web.w} h={SIZE.web.h} top={40} />}
      {party && <Garland w={SIZE.web.w} h={SIZE.web.h} top={40} />}
    </div>
  );
}
