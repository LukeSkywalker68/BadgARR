import { useEffect, useState } from "react";
import { Icon } from "../../shared/icons";
import { copyText } from "../../shared/format";
import { errText } from "../../shared/api";
import { api, rememberNext, useApp, useLoad } from "../state";
import type { CatalogPack, Pack } from "../types";
import { Badge } from "../Badge";
import { galleryBg, isLight } from "./Gallery";
import { profileFromPack } from "../svg";

const SAMPLES: [string, string][] = [
  ["4K movie", "Avengers.Endgame.2019.2160p.UHD.BluRay.REMUX.DV.HDR10.TrueHD.Atmos.7.1-FraMeSToR"],
  ["Series episode", "MobLand.S01E02.1080p.NF.WEB-DL.DDP5.1.Atmos.H.264-NTb"],
  ["1080p Blu-ray", "Godzilla.Minus.One.2023.1080p.BluRay.x264.DTS-HD.MA.5.1-GROUP"],
  ["Your file name", ""],
];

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

function PackView({ url, info, pack, collection }: { url: string; info: CatalogPack | null; pack: Pack; collection: string }) {
  const { me, favorites, toggleFavorite, toast } = useApp();
  const name = info ? info.name : url.split("/").pop()!.replace(/\.json$/i, "");
  const groups = pack.groups.length ? pack.groups : [{ id: "", name: "Badges" }];
  const groupOf = (f: Pack["filters"][number]) => (pack.groups.length ? f.groupId || "" : "");
  const enabled = pack.filters.filter((f) => f.isEnabled !== false).length;
  const light = isLight(info) || (!info && galleryBg() === "light");
  const [sample, setSample] = useState(0);
  const [customInput, setCustomInput] = useState("");
  const [custom, setCustom] = useState("");
  const [hits, setHits] = useState<Set<number>>(new Set());
  const [testMsg, setTestMsg] = useState("");
  const [testing, setTesting] = useState(false);
  const [onlyHits, setOnlyHits] = useState(false);
  const [opened, setOpened] = useState(-1);
  const [making, setMaking] = useState(false);
  const text = sample === 3 ? custom : SAMPLES[sample][1];

  useEffect(() => {
    let live = true;
    setTestMsg("");
    if (!text) {
      setHits(new Set());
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

  const fav = favorites.has(url);
  const makeProfile = async () => {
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

  return (
    <>
      <a className="back" href="#/">← All packs</a>
      <div className="phead">
        <div className="grow">
          <h1>{name}</h1>
          <div className="meta" style={{ marginTop: 6 }}>
            {info && <span>by <b>{info.creator}</b></span>}
            <span className={info ? "dot" : ""}>{pack.filters.length} badges</span>
            <span className="dot">{pack.groups.length} groups</span>
            {info?.note && <span className="dot">{info.note}</span>}
          </div>
        </div>
      </div>
      <div className="layout">
        <div>
          <section className="panel">
            <div className="phd">
              <h2>Live preview</h2>
              <div className="pills">
                {SAMPLES.map(([t], i) => (
                  <button key={i} className={"pill" + (i === sample ? " on" : "")} onClick={() => setSample(i)}>{t}</button>
                ))}
              </div>
            </div>
            <div className={"stream" + (light ? " light" : "")}>
              <div className="poster" aria-hidden="true" />
              <div className="sinfo">
                <div className="ttl">{sample === 3 ? "Your file" : SAMPLES[sample][0]}</div>
                <div className="fname">{text || "Paste a release name below to test it."}</div>
                <div className="row">
                  {testMsg ? <span className="muted">{testMsg}</span> : testing ? <span className="muted">Testing…</span> : text && !matched.length ? <span className="muted">No badges match this name.</span> : matched.map((i) => <Badge key={i} f={pack.filters[i]} />)}
                </div>
              </div>
            </div>
            {sample === 3 && (
              <form className="custom" onSubmit={(e) => (e.preventDefault(), setCustom(customInput.trim()))}>
                <input className="field" type="text" autoFocus value={customInput} onChange={(e) => setCustomInput(e.target.value)} placeholder="Paste a release or file name…" aria-label="Release name" />
                <button className="btn primary" type="submit">Test</button>
              </form>
            )}
            <div className="hits">{text && !testing && !testMsg ? `${matched.length} badge${matched.length === 1 ? "" : "s"} would show on this poster` : ""}</div>
          </section>
          <section className="panel">
            <div className="phd">
              <h2>All badges</h2>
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
                        <span className="tv"><Badge f={f} /></span>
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
        </div>
        <aside className="sidecol">
          <section className="panel">
            <div className="phd"><h2>This pack</h2>{collection && <span className="tag">{collection}</span>}</div>
            <div className="facts" style={{ marginBottom: 14 }}>
              <div className="stat"><b>{pack.filters.length}</b><span>badges</span></div>
              <div className="stat"><b>{enabled}</b><span>turned on</span></div>
              <div className="stat"><b>{pack.groups.length}</b><span>groups</span></div>
              <div className="stat"><b>{info?.animated ? "Yes" : "No"}</b><span>animated</span></div>
            </div>
            <div className="stack">
              <button className={"btn" + (fav ? "" : " primary")} onClick={() => toggleFavorite(url)}>{fav ? "★ In favorites" : "☆ Add to favorites"}</button>
              <button className="btn" onClick={() => copyText(url, toast, "Badge URL copied.")}><Icon name="copy" />Copy badge URL</button>
              {info?.creatorUrl && <a className="btn ghost" href={info.creatorUrl} target="_blank" rel="noopener"><Icon name="ext" />About the creator</a>}
            </div>
          </section>
          <section className="panel">
            <div className="phd"><h2>Use in Silo</h2></div>
            <p className="muted small" style={{ margin: "0 0 12px" }}>Make a profile from this pack. BadgARR picks the badge for each Silo value; you can change any of them, set the badge size and rating badges, then send the profile to your Silo servers.</p>
            <button className="btn primary" onClick={makeProfile} disabled={making} style={{ width: "100%" }}>{making ? "Making the profile…" : "Make a profile"}</button>
          </section>
        </aside>
      </div>
    </>
  );
}
