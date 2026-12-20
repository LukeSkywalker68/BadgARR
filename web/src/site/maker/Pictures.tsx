import { useEffect, useMemo, useState } from "react";
import { errText } from "../../shared/api";
import { api, useApp } from "../state";
import type { Catalog, CatalogPack, Pack } from "../types";
import { ICONS, builtInIcon, type Design } from "./draw";
import { EDITORS, LOGOS, flags, loadIcons, type IconRow, type Weight } from "./library";
import type { Flag } from "./flags";
import { KOMETA_SOURCE, kometaURL, type KometaSet } from "./kometa";
import { KOMETA_NAMES } from "./kometaNames";

/** How a picked picture goes on the badge: as the whole badge (a pack's
 * badge) or beside the text (a logo or a flag). */
export type Place = "whole" | "beside";
export type Pick = (p: Partial<Design>, place: Place) => void;

type Section = "packs" | "logos" | "icons" | "flags" | "upload";
const SECTIONS: [Section, string][] = [["packs", "Pack badges"], ["logos", "Logos"], ["icons", "Icons"], ["flags", "Flags"], ["upload", "Upload"]];
const SHOW = 240; // tiles shown at once; searching finds the rest

const packCache = new Map<string, Promise<Pack>>();
function loadPack(url: string) {
  let p = packCache.get(url);
  if (!p) {
    p = api.get<Pack>("/api/pack?url=" + encodeURIComponent(url));
    packCache.set(url, p);
    p.catch(() => packCache.delete(url));
  }
  return p;
}

type LogoSet = "fr" | KometaSet;
const LOGO_SETS: [LogoSet, string][] = [["fr", "FR streaming"], ["streaming", "Kometa streaming"], ["network", "Kometa networks"], ["studio", "Kometa studios"]];

/** Logos are streaming, network and studio logos without a plate: FR
 * Badges' "Logo Only" set and Kometa's sets, loaded from GitHub. */
function Logos({ d, pick }: { d: Design; pick: Pick }) {
  const [from, setFrom] = useState<LogoSet>("fr");
  const [q, setQ] = useState("");
  const list = from === "fr"
    ? LOGOS.map((l) => ({ name: l.name, thumb: l.url, url: l.url }))
    : KOMETA_NAMES[from].map((name) => ({ name, thumb: kometaURL({ set: from, name }, "thumb"), url: kometaURL({ set: from, name }, "logo") }));
  const shown = list.filter((l) => has(q.trim().toLowerCase(), l.name));
  return (
    <>
      <div className="mk-logobar">
        <select className="field" value={from} onChange={(e) => setFrom(e.target.value as LogoSet)} aria-label="Logo set">
          {LOGO_SETS.map(([k, l]) => <option key={k} value={k}>{l} ({k === "fr" ? LOGOS.length : KOMETA_NAMES[k].length})</option>)}
        </select>
        <input className="field" type="search" placeholder="Search logos" value={q} onChange={(e) => setQ(e.target.value)} aria-label="Search logos" />
      </div>
      <div className="mk-grid">
        {shown.slice(0, SHOW).map((l) => (
          <button key={l.url} className={"mk-tile" + (d.pic === l.url ? " on" : "")} title={l.name} onClick={() => pick({ pic: l.url, pnm: l.name + " logo" }, "beside")}>
            <img src={l.thumb} alt={l.name} loading="lazy" />
          </button>
        ))}
        {!shown.length && <span className="muted small">No logo by that name.</span>}
      </div>
      <p className="muted small">
        {from === "fr" ? (
          <>Streaming logos from the "Logo Only" set of <a href="https://github.com/farizmohd70/FR-Badges" target="_blank" rel="noopener">FR Badges</a>, downloaded from there when you pick one.</>
        ) : (
          <>Logos from Kometa's <a href={KOMETA_SOURCE} target="_blank" rel="noopener">Default-Images</a>, downloaded from GitHub when you pick one.</>
        )}{" "}
        Each logo belongs to its company.
      </p>
    </>
  );
}

const has = (q: string, ...s: string[]) => !q || s.some((x) => x.toLowerCase().includes(q));

/** Pictures is the Picture tab's library: a badge from any pack on
 * nuviobadges.com, a logo, an icon, a flag or your own image. */
export function Pictures({ d, set, pick, onUpload, current, packUrl, packName }: {
  d: Design;
  set: (p: Partial<Design>) => void;
  pick: Pick;
  onUpload: (f: File | undefined) => void;
  current?: { name: string; imageURL: string }; // the value's badge now, from the pack
  packUrl?: string;
  packName?: string;
}) {
  const [sec, setSec] = useState<Section>(current || packUrl ? "packs" : "icons");
  return (
    <div className="mk-lib">
      <div className="seg mk-sub" role="tablist" aria-label="Where the picture comes from">
        {SECTIONS.map(([k, l]) => (
          <button key={k} role="tab" aria-selected={sec === k} className={sec === k ? "on" : ""} onClick={() => setSec(k)}>{l}</button>
        ))}
      </div>
      {sec === "packs" && <PackBadges d={d} pick={pick} current={current} packUrl={packUrl} packName={packName} />}
      {sec === "logos" && <Logos d={d} pick={pick} />}
      {sec === "icons" && <Icons d={d} set={set} />}
      {sec === "flags" && <Flags d={d} pick={pick} />}
      {sec === "upload" && (
        <div className="mk-upload">
          <input type="file" accept="image/png,image/jpeg,image/webp,image/gif,image/avif,image/svg+xml" onChange={(e) => onUpload(e.target.files?.[0])} />
          <p className="muted small">PNG, JPG, WebP, GIF, AVIF or SVG. Only use images you have the right to use. A badge you made in another editor works too: download it there as a PNG and add it here.</p>
        </div>
      )}
      <details className="mk-editors">
        <summary>Other badge editors</summary>
        <p className="muted small">These sites have their own maker, templates or studio. Make a badge there, download it, then add it with Upload.</p>
        <ul>
          {EDITORS.map((e) => (
            <li key={e.url}><a href={e.url} target="_blank" rel="noopener">{e.name}</a> <span className="muted small">{e.what}</span></li>
          ))}
        </ul>
      </details>
    </div>
  );
}

function PackBadges({ d, pick, current, packUrl, packName }: {
  d: Design; pick: Pick; current?: { name: string; imageURL: string }; packUrl?: string; packName?: string;
}) {
  const { catalog } = useApp();
  const [cat, setCat] = useState<Catalog | null>(null);
  const [src, setSrc] = useState("");
  const [url, setUrl] = useState(packUrl || "");
  const [pack, setPack] = useState<Pack | null>(null);
  const [q, setQ] = useState("");
  const [err, setErr] = useState("");

  useEffect(() => {
    catalog()
      .then((c) => {
        setCat(c);
        const mine = c.packs.find((p) => p.url === packUrl);
        setSrc(mine ? mine.collection : packUrl ? "mine" : c.collections?.[0]?.id || c.packs[0]?.collection || "");
        if (!packUrl) setUrl(c.packs.find((p) => p.collection === (c.collections?.[0]?.id || c.packs[0]?.collection))?.url || "");
      })
      .catch((e) => setErr(errText(e)));
  }, [catalog, packUrl]);

  useEffect(() => {
    if (!url) return;
    let live = true;
    setPack(null);
    setErr("");
    loadPack(url).then((p) => live && setPack(p)).catch((e) => live && setErr(errText(e)));
    return () => {
      live = false;
    };
  }, [url]);

  const sources = useMemo(() => {
    if (!cat) return [];
    const named = new Map((cat.collections || []).map((c) => [c.id, c.name]));
    const ids = [...new Set(cat.packs.map((p) => p.collection))];
    ids.sort((a, b) => [...named.keys()].indexOf(a) - [...named.keys()].indexOf(b));
    return ids.map((id) => ({ id, name: named.get(id) || id }));
  }, [cat]);
  const packs: CatalogPack[] = useMemo(
    () => (cat ? cat.packs.filter((p) => p.collection === src).sort((a, b) => a.name.localeCompare(b.name)) : []),
    [cat, src],
  );
  const info = cat?.packs.find((p) => p.url === url);
  const name = info?.name || (url === packUrl ? packName : "") || "this pack";
  const ql = q.trim().toLowerCase();
  const badges = (pack?.filters || []).filter((f) => f.imageURL && has(ql, f.name));
  const groups = new Map((pack?.groups || []).map((g) => [g.id, g.name]));

  const chooseSource = (id: string) => {
    setSrc(id);
    setUrl(id === "mine" ? packUrl || "" : cat?.packs.filter((p) => p.collection === id).sort((a, b) => a.name.localeCompare(b.name))[0]?.url || "");
  };

  return (
    <>
      {current && (
        <div className="mk-current">
          <img src={current.imageURL} alt="" />
          <span className="grow"><b>{current.name}</b><br /><span className="muted small">This value's badge now</span></span>
          <button className="btn sm" onClick={() => pick({ pic: current.imageURL, pnm: current.name }, "whole")}>Edit this badge</button>
        </div>
      )}
      <div className="mk-pick">
        <select className="field" value={src} onChange={(e) => chooseSource(e.target.value)} aria-label="Source">
          {packUrl && !cat?.packs.some((p) => p.url === packUrl) && <option value="mine">This profile's pack</option>}
          {sources.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
        </select>
        {src !== "mine" && (
          <select className="field" value={url} onChange={(e) => setUrl(e.target.value)} aria-label="Pack">
            {packs.map((p) => <option key={p.url} value={p.url}>{p.name} · {p.creator} ({p.badges})</option>)}
          </select>
        )}
        <input className="field" type="search" placeholder="Search badges" value={q} onChange={(e) => setQ(e.target.value)} />
      </div>
      {err && <div className="msg bad">{err}</div>}
      {!pack && !err && <p className="muted small">Loading the badges…</p>}
      {pack && (
        <div className="mk-grid wide">
          {badges.slice(0, SHOW).map((f) => (
            <button key={f.id} className={"mk-tile" + (d.pic === f.imageURL ? " on" : "")} title={f.name + (f.groupId && groups.get(f.groupId) ? " · " + groups.get(f.groupId) : "")}
              onClick={() => pick({ pic: f.imageURL!, pnm: `${f.name} · ${name}` }, "whole")}>
              <img src={f.imageURL} alt={f.name} loading="lazy" onError={(e) => ((e.target as HTMLElement).parentElement!.hidden = true)} />
            </button>
          ))}
          {!badges.length && <p className="muted small">No badge in this pack matches.</p>}
        </div>
      )}
      {badges.length > SHOW && <p className="muted small">Showing {SHOW} of {badges.length}. Search to find the others.</p>}
      <p className="muted small">
        {info ? <>From <b>{info.name}</b> by {info.creatorUrl ? <a href={info.creatorUrl} target="_blank" rel="noopener">{info.creator}</a> : info.creator}. </> : null}
        The packs are the ones <a href="https://nuviobadges.com/sources.html" target="_blank" rel="noopener">nuviobadges.com</a> lists. The images stay on their creators' sites; the one you pick is downloaded from there into your badge, for your own Silo.
      </p>
    </>
  );
}

function Icons({ d, set }: { d: Design; set: (p: Partial<Design>) => void }) {
  const [w, setW] = useState<"basic" | Weight>(/^ph:(regular|bold|fill)\//.exec(d.ic)?.[1] as Weight || "fill");
  const [rows, setRows] = useState<IconRow[] | null>(null);
  const [q, setQ] = useState("");
  const [err, setErr] = useState("");
  useEffect(() => {
    setErr(""); // an earlier style's error does not stay
    if (w === "basic") return;
    let live = true;
    setRows(null);
    loadIcons(w).then((r) => live && setRows(r)).catch((e) => live && setErr(errText(e)));
    return () => {
      live = false;
    };
  }, [w]);
  const ql = q.trim().toLowerCase();
  const found = (rows || []).filter(([n, tags]) => has(ql, n.replace(/-/g, " "), tags));
  const svg = (path: string, grid: number, stroke = false) => (
    <svg viewBox={`0 0 ${grid} ${grid}`} aria-hidden="true">
      <path d={path} fill={stroke ? "none" : "currentColor"} stroke={stroke ? "currentColor" : "none"} strokeWidth={stroke ? 3 : 0} strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
  return (
    <>
      <p className="muted small">An icon goes before the text, in the text colour.</p>
      <div className="mk-pick">
        <div className="seg" role="group" aria-label="Icon style">
          {([["basic", "Basic"], ["regular", "Regular"], ["bold", "Bold"], ["fill", "Filled"]] as const).map(([k, l]) => (
            <button key={k} className={w === k ? "on" : ""} onClick={() => setW(k)}>{l}</button>
          ))}
        </div>
        {w !== "basic" && <input className="field" type="search" placeholder="Search 1,500 icons: film, sound, star…" value={q} onChange={(e) => setQ(e.target.value)} />}
        <button className={"pill" + (!d.ic ? " on" : "")} onClick={() => set({ ic: "" })}>No icon</button>
      </div>
      {err && <div className="msg bad">{err}</div>}
      <div className="mk-grid icons">
        {w === "basic"
          ? ICONS.map(([k, l]) => {
              const b = builtInIcon(k);
              return <button key={k} className={"mk-tile" + (d.ic === k ? " on" : "")} title={l} onClick={() => set({ ic: k })}>{svg(b.d, 24, b.stroke)}</button>;
            })
          : found.slice(0, SHOW).map(([n, , path]) => {
              const k = `ph:${w}/${n}`;
              return <button key={k} className={"mk-tile" + (d.ic === k ? " on" : "")} title={n.replace(/-/g, " ")} onClick={() => set({ ic: k })}>{svg(path, 256)}</button>;
            })}
      </div>
      {w !== "basic" && !rows && !err && <p className="muted small">Loading the icons…</p>}
      {w !== "basic" && rows && found.length > SHOW && <p className="muted small">Showing {SHOW} of {found.length}. Search to find the others.</p>}
      <p className="muted small">{w === "basic" ? "The icons of the FR Badges maker." : <>Icons by <a href="https://phosphoricons.com/" target="_blank" rel="noopener">Phosphor</a> (MIT).</>}</p>
    </>
  );
}

function Flags({ d, pick }: { d: Design; pick: Pick }) {
  const [list, setList] = useState<Flag[] | null>(null);
  const [shape, setShape] = useState<"4x3" | "1x1">(d.pic.startsWith("flag:1x1/") ? "1x1" : "4x3");
  const [q, setQ] = useState("");
  const [err, setErr] = useState("");
  useEffect(() => {
    flags().then((m) => setList(m.FLAGS)).catch((e) => setErr(errText(e)));
  }, []);
  const ql = q.trim().toLowerCase();
  const found = (list || []).filter((f) => has(ql, f.name, f.code));
  return (
    <>
      <div className="mk-pick">
        <div className="seg" role="group" aria-label="Flag shape">
          <button className={shape === "4x3" ? "on" : ""} onClick={() => setShape("4x3")}>Wide</button>
          <button className={shape === "1x1" ? "on" : ""} onClick={() => setShape("1x1")}>Square</button>
        </div>
        <input className="field" type="search" placeholder="Search by country or code" value={q} onChange={(e) => setQ(e.target.value)} />
      </div>
      {err && <div className="msg bad">{err}</div>}
      {!list && !err && <p className="muted small">Loading the flags…</p>}
      <div className="mk-grid">
        {found.map((f) => {
          const src = `flag:${shape}/${f.code}`;
          return (
            <button key={f.code} className={"mk-tile flag" + (d.pic === src ? " on" : "")} title={f.name}
              onClick={() => pick({ pic: src, pnm: f.name + " flag", psh: shape === "1x1" ? 2 : 1 }, "beside")}>
              <img src={shape === "1x1" ? f.square : f.wide} alt={f.name} loading="lazy" />
            </button>
          );
        })}
      </div>
      <p className="muted small">Flags by <a href="https://github.com/lipis/flag-icons" target="_blank" rel="noopener">flag-icons</a> (MIT). Square flags start as circles; change the shape under Picture.</p>
    </>
  );
}
