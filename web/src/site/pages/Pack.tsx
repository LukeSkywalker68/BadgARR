import { useEffect, useRef, useState } from "react";
import { Icon } from "../../shared/icons";
import { copyText } from "../../shared/format";
import { errText } from "../../shared/api";
import { Poster, type PosterBadge } from "../../shared/Poster";
import { api, rememberNext, useApp, useLoad } from "../state";
import type { CatalogPack, Pack, PosterItem } from "../types";
import { Badge } from "../Badge";
import { galleryBg, isLight } from "./Gallery";
import { profileFromPack } from "../svg";
import { useApply } from "../apply";
import { lookupPoster, posterLabel, usePosters } from "../posters";
import { PosterStrip } from "../PosterStrip";
import { STANDARD, artURL, plateOf } from "../art";
import { useDesign } from "../design";
import { PackTop } from "../new/PackTop";
import { FilmRow, Shelf } from "../new/tiles";

export function PackPage({ url }: { url: string }) {
  const { catalog, cachedCatalog } = useApp();
  const { data, error } = useLoad(async () => {
    const [cat, pack] = await Promise.all([catalog().catch(() => null), api.get<Pack>("/api/pack?url=" + encodeURIComponent(url))]);
    return { info: cat?.packs.find((p) => p.url === url) || null, pack };
  }, [url]);
  if (error)
    return (
      <>
        <a className="back" href="#/">← All packs</a>
        <div className="empty" style={{ marginTop: 14 }}>
          {error.message} {error.status === 401 && <a href="#/signin">Sign in</a>}
        </div>
      </>
    );
  if (!data)
    return (
      <>
        <a className="back" href="#/">← All packs</a>
        <p className="muted">Loading the pack…</p>
      </>
    );
  const colName = data.info && cachedCatalog ? (cachedCatalog.collections || []).find((c) => c.id === data.info!.collection) : null;
  return <PackView url={url} info={data.info} pack={data.pack} collection={colName?.name || ""} />;
}

// The chosen poster stays chosen while you browse packs.
let chosenPoster = "";
const CUSTOM = "custom"; // the "Your file name" tile
let customName = "";
// The group of badges whose group the pack does not declare (no pack id has a NUL).
const OTHER = "\u0000other";
// Badges show as Silo gets them (standard size, plates) or as the pack has them.
let showAsSilo = true;

function PackView({ url, info, pack, collection }: { url: string; info: CatalogPack | null; pack: Pack; collection: string }) {
  const { me, favorites, toggleFavorite, toast } = useApp();
  const { apply, element } = useApply();
  const { silo, samples, loaded } = usePosters();
  const isNew = useDesign() === "new";
  const name = info ? info.name : url.split("/").pop()!.replace(/\.json$/i, "");
  // A pack without groups shows one "Badges" group; in a pack with groups,
  // badges without a known group go under "Other".
  const declared = pack.groups ?? [];
  const known = new Set(declared.map((g) => g.id));
  const groupOf = (f: Pack["filters"][number]) => (!declared.length ? "" : f.groupId && known.has(f.groupId) ? f.groupId : OTHER);
  const groups = !declared.length
    ? [{ id: "", name: "Badges" }]
    : pack.filters.some((f) => groupOf(f) === OTHER)
      ? [...declared, { id: OTHER, name: "Other" }]
      : declared;
  const enabled = pack.filters.filter((f) => f.isEnabled !== false).length;
  const light = isLight(info) || (!info && galleryBg() === "light");

  // Your own Silo posters come first and are picked by default.
  const all = [...silo, ...samples];
  const [pick, setPick] = useState(chosenPoster);
  const [customInput, setCustomInput] = useState(customName);
  const [custom, setCustom] = useState(customName);
  const [customPoster, setCustomPoster] = useState<string | undefined>();
  useEffect(() => {
    if (loaded && !pick) setPick(silo.length ? silo[Math.floor(Math.random() * silo.length)].id : samples[0].id);
  }, [loaded, pick, silo, samples]);
  const isCustom = pick === CUSTOM;
  const sel: PosterItem | undefined = isCustom ? undefined : all.find((p) => p.id === pick) || all[0];
  const text = isCustom ? custom : sel?.fileName || "";

  const [hits, setHits] = useState<Set<number>>(new Set());
  const [testMsg, setTestMsg] = useState("");
  const [testing, setTesting] = useState(false);
  const [onlyHits, setOnlyHits] = useState(false);
  const [opened, setOpened] = useState(-1);
  const [making, setMaking] = useState(false);
  const [asSilo, setAsSilo] = useState(showAsSilo);
  // Choosing your own release name opens its field: move there.
  const customField = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (isCustom) customField.current?.focus();
  }, [isCustom]);
  const look = asSilo ? STANDARD : null;

  useEffect(() => {
    let live = true;
    setTestMsg("");
    if (!text) {
      // A test still running for the previous name no longer counts.
      setHits(new Set());
      setTesting(false);
      return;
    }
    setTesting(true);
    api.post<{ matches: number[][] }>("/api/test", { url, names: [text] }).then(
      (r) => live && (setHits(new Set(r.matches[0])), setTesting(false)),
      (e) => live && (setTestMsg(errText(e)), setTesting(false)),
    );
    return () => {
      live = false;
    };
  }, [url, text]);

  useEffect(() => {
    let live = true;
    setCustomPoster(undefined);
    if (isCustom && custom && me.posterLookup) void lookupPoster(custom).then((img) => live && setCustomPoster(img || undefined));
    return () => {
      live = false;
    };
  }, [isCustom, custom, me.posterLookup]);

  const choose = (id: string) => {
    chosenPoster = id;
    setPick(id);
  };
  const fav = favorites.has(url);
  const customize = async () => {
    if (!me.user) {
      rememberNext(location.hash);
      location.hash = "#/signin";
      toast("Sign in to make profiles.");
      return;
    }
    setMaking(true);
    try {
      location.hash = "#/profile/" + (await profileFromPack(url, name, toast));
    } catch (e) {
      toast(errText(e));
      setMaking(false);
    }
  };
  const matched = [...hits].sort((a, b) => a - b);
  const onPoster: PosterBadge[] = matched.slice(0, 6).map((i) => {
    const f = pack.filters[i];
    return { key: String(i), image: f.imageURL ? artURL(f.imageURL, plateOf(f), look) : undefined, text: f.name, position: "top-left" };
  });
  const posterImage = isCustom ? customPoster : sel?.image;
  const title = isCustom ? "Your file" : sel ? posterLabel(sel) : "";

  // The parts both designs show.
  const matching = (
    <div className={"row stream-row" + (light ? " light" : "")}>
      {testMsg ? <span className="muted">{testMsg}</span> : testing ? <span className="muted">Testing…</span> : text && !matched.length ? <span className="muted">No badges match this name.</span> : matched.map((i) => <Badge key={i} f={pack.filters[i]} look={look} />)}
    </div>
  );
  const customForm = isCustom && (
    <form className="custom" onSubmit={(e) => (e.preventDefault(), (customName = customInput.trim()), setCustom(customInput.trim()))}>
      <input ref={customField} className="field" type="text" value={customInput} onChange={(e) => setCustomInput(e.target.value)} placeholder="Paste a release or file name…" aria-label="Release name" />
      <button className="btn primary" type="submit">Test</button>
    </form>
  );
  const allBadges = (
    <section className="panel">
      <div className="phd">
        <h2>All badges</h2>
        <div className="seg" role="group" aria-label="Badge look">
          {([["silo", "As in Silo"], ["pack", "Original"]] as const).map(([k, label]) => (
            <button key={k} className={(k === "silo") === asSilo ? "on" : ""} onClick={() => ((showAsSilo = k === "silo"), setAsSilo(k === "silo"))}
              title={k === "silo" ? "Every badge one size, bare logos on their plate: what Silo shows" : "The images as the pack has them"}>{label}</button>
          ))}
        </div>
        <label className="toggle"><input type="checkbox" checked={onlyHits} onChange={(e) => setOnlyHits(e.target.checked)} /> Only badges that match</label>
      </div>
      {groups.map((g) => {
        const items = pack.filters.map((f, i) => [f, i] as const).filter(([f, i]) => groupOf(f) === g.id && (!onlyHits || hits.has(i)));
        if (!items.length) return null;
        return (
          <div className="group" key={g.id}>
            <h3>{g.name} <i>{items.length}</i></h3>
            <div className={"tiles" + (light ? " light" : "")}>
              {items.map(([f, i]) => (
                <button key={i} className={"tile" + (hits.has(i) ? " hit" : "") + (f.isEnabled === false ? " off" : "") + (i === opened ? " open" : "")} onClick={() => setOpened(opened === i ? -1 : i)} title={f.name + (f.isEnabled === false ? " (off in this pack)" : "")}>
                  <span className="tv"><Badge f={f} look={look} /></span>
                  <span className="lbl">{f.name}</span>
                </button>
              ))}
            </div>
            {items.some(([, i]) => i === opened) && (
              <div className="pattern"><b>{pack.filters[opened].name}</b> matches: {pack.filters[opened].pattern || "(no pattern)"}</div>
            )}
          </div>
        );
      })}
      {onlyHits && !hits.size && <p className="muted">No badge in this pack matches the test name.</p>}
      {!!pack.broken?.length && <p className="muted small">{pack.broken.length} badge pattern(s) could not be read and never match.</p>}
    </section>
  );

  if (isNew)
    return (
      <>
        <PackTop name={name} info={info} count={pack.filters.length} fav={fav} making={making} onApply={() => apply({ pack: { url, name } })} onCustomize={customize}
          onStar={() => toggleFavorite(url)} onCopy={() => copyText(url, toast, "Badge URL copied.")} />
        <Shelf title={silo.length || !loaded ? "On your films" : "On posters"} more={!isCustom && <button className="n-more" onClick={() => choose(CUSTOM)}>Try a file name</button>}>
          <FilmRow url={url} films={all} pick={isCustom ? "" : sel?.id || ""} onPick={choose} />
        </Shelf>
        <section className={"n-file" + (isCustom || sel ? "" : " wait")} aria-label="Badges on this file">
          <b>{isCustom ? "Your file name" : title || "\u00a0"}</b>
          {customForm || <span className="fname">{text || "\u00a0"}</span>}
          {matching}
        </section>
        {allBadges}
        {element}
      </>
    );

  return (
    <>
      <a className="back" href="#/">← All packs</a>
      <div className="phead">
        <div className="grow">
          <h1>{name}</h1>
          <div className="meta" style={{ marginTop: 6 }}>
            {info && <span>by <b>{info.creator}</b></span>}
            <span className={info ? "dot" : ""}>{pack.filters.length} badges</span>
            <span className="dot">{declared.length} groups</span>
            {info?.note && <span className="dot">{info.note}</span>}
          </div>
        </div>
      </div>
      <div className="layout">
        <div>
          <section className="panel">
            <div className="phd">
              <h2>Live preview</h2>
              <span className="sub">{text && !testing && !testMsg ? `${matched.length} badge${matched.length === 1 ? "" : "s"} on this poster` : ""}</span>
            </div>
            <div className="lp">
              <Poster badges={onPoster} image={posterImage} width={210} title={title || "Your file"} light={light && !posterImage} limits={false} />
              <div className="lpinfo">
                <div className="ttl">{title}</div>
                <div className="src">
                  {isCustom ? "A file name you typed" : sel?.server ? `From your Silo server “${sel.server}”` : "Sample release"}
                </div>
                <div className="fname">{text || "Type a release or file name below to test it."}</div>
                {matching}
                {customForm}
              </div>
            </div>
            <div className="pickers">
              {silo.length > 0 && (
                <>
                  <h4>From your Silo</h4>
                  <PosterStrip items={silo} pick={pick} onPick={choose} />
                </>
              )}
              <h4>{silo.length ? "Samples" : "Samples · connect Silo to see your own posters here"}</h4>
              <PosterStrip items={samples} pick={pick} onPick={choose} custom={() => choose(CUSTOM)} />
            </div>
          </section>
          {allBadges}
        </div>
        <aside className="sidecol">
          <section className="panel">
            <div className="phd"><h2>Use in Silo</h2></div>
            <p className="muted small" style={{ margin: "0 0 12px" }}>
              Apply puts this pack's badges on your Silo posters: BadgARR picks the badge for each Silo value and your Silo server applies it within a minute.
            </p>
            <div className="stack">
              <button className="btn primary" onClick={() => apply({ pack: { url, name } })}>Apply</button>
              <button className="btn" onClick={customize} disabled={making}>{making ? "Making the profile…" : "Customize first"}</button>
            </div>
          </section>
          <section className="panel">
            <div className="phd"><h2>This pack</h2>{collection && <span className="tag">{collection}</span>}</div>
            <div className="facts" style={{ marginBottom: 14 }}>
              <div className="stat"><b>{pack.filters.length}</b><span>badges</span></div>
              <div className="stat"><b>{enabled}</b><span>turned on</span></div>
              <div className="stat"><b>{declared.length}</b><span>groups</span></div>
              <div className="stat"><b>{info?.animated ? "Yes" : "No"}</b><span>animated</span></div>
            </div>
            <div className="stack">
              <button className={"btn" + (fav ? "" : " ghost")} onClick={() => toggleFavorite(url)}>{fav ? "★ In favorites" : "☆ Add to favorites"}</button>
              <button className="btn ghost" onClick={() => copyText(url, toast, "Badge URL copied.")}><Icon name="copy" />Copy badge URL</button>
              {info?.creatorUrl && <a className="btn ghost" href={info.creatorUrl} target="_blank" rel="noopener"><Icon name="ext" />About the creator</a>}
            </div>
          </section>
        </aside>
      </div>
      {element}
    </>
  );
}
