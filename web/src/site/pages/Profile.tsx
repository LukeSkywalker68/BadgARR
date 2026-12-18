import { Suspense, lazy, useEffect, useMemo, useRef, useState } from "react";
import { errText } from "../../shared/api";
import { Poster, type PosterBadge } from "../../shared/Poster";
import { Icon } from "../../shared/icons";
import { api, useApp, useLoad } from "../state";
import type { Assignment, Kit, Look, MappingRow, Pack, Plate, Profile, RatingSetting } from "../types";
import { NeedUser } from "../App";
import { defaultRatings, withPngs, withRatingLogos } from "../svg";
import { useApply } from "../apply";
import { posterLabel, usePosters } from "../posters";
import { PosterStrip } from "../PosterStrip";
import { BadgeLookPanel } from "../LookPanels";
import { artSrc, fallback, isMade, plateOf, useArtRedraw } from "../art";
import type { Made } from "../maker/MakeBadge";
import type { ManyItem } from "../maker/MakeMany";
import type { Part } from "../maker/PackStyle";

// The badge maker loads only when it is opened (with its fonts).
const MakeBadge = lazy(() => import("../maker/MakeBadge").then((m) => ({ default: m.MakeBadge })));
const MakeMany = lazy(() => import("../maker/MakeMany").then((m) => ({ default: m.MakeMany })));
// A value's badge from the pack (not one made here), which the maker can start from.
const packBadge = (a?: Assignment) => (a && !isMade(a.imageURL) && /^https?:\/\//i.test(a.imageURL) ? { name: a.name, imageURL: a.imageURL } : undefined);

type Loaded = { prof: Profile; kit: Kit; pack: Pack | null; rows: MappingRow[] };

export function ProfileEditor({ id }: { id: number }) {
  const { me, kit } = useApp();
  const { data, error } = useLoad<Loaded>(async () => {
    const [prof, k] = await Promise.all([api.get<Profile>("/api/profiles/" + id), kit()]);
    let pack: Pack | null = null, rows: MappingRow[] = [];
    if (prof.packUrl) {
      [pack, rows] = await Promise.all([
        api.get<Pack>("/api/pack?url=" + encodeURIComponent(prof.packUrl)).catch(() => null),
        api.post<{ rows: MappingRow[] }>("/api/mapping", { url: prof.packUrl }).then((m) => m.rows).catch(() => []),
      ]);
    }
    return { prof, kit: k, pack, rows };
  }, [id, me.user]);
  if (!me.user) return <NeedUser what="edit profiles" />;
  if (error)
    return (
      <>
        <a className="back" href="#/profiles">← Profiles</a>
        <div className="empty" style={{ marginTop: 14 }}>{error.message}</div>
      </>
    );
  if (!data)
    return (
      <>
        <a className="back" href="#/profiles">← Profiles</a>
        <p className="muted">Loading the profile…</p>
      </>
    );
  return <Editor {...data} />;
}

const SCORES: Record<string, string> = { rating_imdb: "8.4", rating_tmdb: "79%", rating_rt: "91%", rating_rt_audience: "88%" };

/** scoreOf shows a title's real score when its poster came from Silo: IMDb
 * out of 10, the others as a percentage. Rotten Tomatoes is always a
 * percentage; only TMDb may come out of 10. */
function scoreOf(id: string, ratings?: Record<string, number>) {
  const v = ratings?.[id];
  if (v === undefined) return SCORES[id];
  if (id === "rating_imdb") return v.toFixed(1);
  return `${Math.round(id === "rating_tmdb" && v <= 10 ? v * 10 : v)}%`;
}

function Editor({ prof, kit, pack, rows }: Loaded) {
  const { toast } = useApp();
  const { apply, element } = useApply();
  const { silo, samples } = usePosters();
  // The preview uses a poster from your Silo when there is one; any other
  // can be picked under it.
  const [posterId, setPosterId] = useState("");
  // Until one is picked, a random title from your Silo (fixed for the visit).
  const [luck] = useState(() => Math.random());
  const sample = [...silo, ...samples].find((p) => p.id === posterId) || silo[Math.floor(luck * silo.length)] || samples[0];
  const d = prof.data;
  const [name, setName] = useState(prof.name);
  const [assigned, setAssigned] = useState<Record<string, Assignment>>(() => Object.fromEntries(d.assignments.map((a) => [a.target, a])));
  const [opts, setOpts] = useState({ enableBadges: d.enableBadges, replaceExisting: d.replaceExisting, fillCombined: d.fillCombined });
  const [level, setLevel] = useState(d.badgeSize || 1);
  const [manageSize, setManageSize] = useState(d.badgeSize > 0);
  const [manageRatings, setManageRatings] = useState(d.manageRatings);
  const [ratings, setRatings] = useState<RatingSetting[]>(() => {
    const saved = Object.fromEntries((d.ratings || []).map((r) => [r.id, r]));
    return defaultRatings(kit.ratings).map((r) => ({ ...r, ...saved[r.id] }));
  });
  const [positions, setPositions] = useState<Record<string, string>>(d.positions || {});
  const [look, setLook] = useState<Look | null>(d.look || null);
  const [showAll, setShowAll] = useState(false);
  // The value whose badge is being made in the maker.
  const [making, setMaking] = useState<{ id: string; label: string; text: string; parts?: Part[] } | null>(null);
  // The values whose missing badges are being made in one go.
  const [many, setMany] = useState<{ title: string; items: ManyItem[] } | null>(null);
  useArtRedraw();
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);
  const [saveMsg, setSaveMsg] = useState("Silo servers using this profile pick up changes within a minute.");
  // Every edit counts here, so a save that returns knows whether the profile
  // changed while it ran.
  const edits = useRef(0);
  const touched = () => {
    edits.current++;
    setDirty(true);
  };
  const change = <T,>(set: (v: T) => void) => (v: T) => (set(v), touched());

  useEffect(() => {
    window.onbeforeunload = dirty ? () => true : null;
    return () => {
      window.onbeforeunload = null;
    };
  }, [dirty]);

  // Badges that can go on a value: the pack's images, the ones whose
  // pattern matched that value first.
  const choices = useMemo(
    () => (pack ? pack.filters : []).filter((f) => f.imageURL).map((f) => ({ name: f.name, imageURL: f.imageURL!, plate: plateOf(f) as Plate | undefined })),
    [pack],
  );
  const suggested = useMemo(() => {
    const s: Record<string, string[]> = {};
    for (const r of rows) for (const c of r.candidates || []) (s[c] ||= []).push(r.imageURL);
    return s;
  }, [rows]);

  const setValue = (target: string, imageURL: string) => {
    setAssigned((cur) => {
      const next = { ...cur };
      if (!imageURL) delete next[target];
      else if (!cur[target] || cur[target].imageURL !== imageURL) {
        const c = choices.find((x) => x.imageURL === imageURL);
        // A badge made for another value can go here too.
        const m = Object.values(cur).find((a) => a.imageURL === imageURL);
        next[target] = c ? { target, name: c.name, imageURL, plate: c.plate } : m ? { ...m, target } : cur[target];
      }
      return next;
    });
    touched();
  };
  // A made badge sits on the pack's usual plate, like the pack's own badges.
  const packPlate = useMemo(() => {
    const n: Record<string, [number, Plate | undefined]> = {};
    for (const c of choices) {
      const k = JSON.stringify(c.plate || null);
      n[k] = [(n[k]?.[0] || 0) + 1, c.plate];
    }
    return Object.values(n).sort((a, b) => b[0] - a[0])[0]?.[1];
  }, [choices]);
  const madeMany = (made: Record<string, Made>) => {
    setAssigned((cur) => {
      const next = { ...cur };
      for (const [target, m] of Object.entries(made)) next[target] = { target, name: m.name, imageURL: m.imageURL, design: m.design, plate: packPlate };
      return next;
    });
    touched();
  };
  // The pack's badges a combined value (DV HLG) can be joined from: one for each part, when every part has one.
  const partsOf = (badge: string, t: Kit["targets"][number]): Part[] | undefined => {
    if (!t.parts || t.parts.length < 2) return undefined;
    const ps = t.parts.map((k) => packBadge(assigned[badge + "|" + k]));
    return ps.every(Boolean) ? ps.map((p) => ({ name: p!.name, url: p!.imageURL })) : undefined;
  };
  const textOf = (t: Kit["targets"][number]) => (t.parts?.length ? t.parts.join("+") : t.label || t.key);
  const madeBadge = (target: string, m: Made) => {
    setAssigned((cur) => ({ ...cur, [target]: { target, name: m.name, imageURL: m.imageURL, design: m.design, plate: packPlate } }));
    touched();
    setMaking(null);
  };
  const setRating = (rid: string, patch: Partial<RatingSetting>) => {
    setRatings((list) =>
      list.map((r) => {
        if (r.id !== rid) return r;
        const next = { ...r, ...patch };
        // A drawing belongs to the logo it was drawn from.
        if (patch.logo !== undefined && patch.logo !== r.logo) delete next.imageData;
        return next;
      }),
    );
    touched();
  };

  // The poster shows one image per badge, as a title with those values would.
  const posterBadges: PosterBadge[] = [];
  const placeOf = (badge: string) => positions[badge] || kit.defaultPositions[badge] || "top-left";
  for (const badge of kit.order) {
    const t = kit.targets.find((t) => t.badge === badge && assigned[badge + "|" + t.key]);
    if (!t) continue;
    const a = assigned[badge + "|" + t.key];
    posterBadges.push({ key: badge, image: artSrc(a, look), text: a.name, position: placeOf(badge) });
  }
  if (manageRatings)
    for (const r of ratings.filter((r) => r.enabled)) {
      const b = kit.ratings.find((x) => x.id === r.id)!;
      const logo = b.logos.find((l) => l.key === r.logo);
      posterBadges.push({ key: r.id, image: logo?.url, text: b.label.replace(/ \(.*\)$/, ""), position: r.position || b.defaultPosition, score: scoreOf(r.id, sample?.ratings), rating: true });
    }

  const save = async (): Promise<boolean> => {
    setSaving(true);
    let ok = false;
    // Each badge keeps its plate colours from the pack (older profiles have none).
    const list = Object.values(assigned).map((a) => ({ ...a, plate: a.plate || choices.find((c) => c.imageURL === a.imageURL)?.plate }));
    const started = edits.current;
    const failed = await withPngs(list, setSaveMsg);
    try {
      const drawnRatings = manageRatings ? await withRatingLogos(ratings, kit.ratings, setSaveMsg) : ratings;
      const saved = await api.put<Profile>("/api/profiles/" + prof.id, {
        name, packUrl: prof.packUrl, packName: prof.packName,
        data: { assignments: list, ...opts, badgeSize: manageSize ? level : 0, manageRatings, ratings: drawnRatings, positions, look },
      });
      const drawFailed = failed.length ? ` ${failed.length} SVG badge(s) could not be drawn: ${failed.join("; ")}` : "";
      if (edits.current === started) {
        setAssigned(Object.fromEntries(saved.data.assignments.map((a) => [a.target, a])));
        setRatings(drawnRatings);
        setDirty(false);
        setSaveMsg(drawFailed ? `Saved, but${drawFailed}` : "Saved. Silo servers using this profile pick it up within a minute.");
      } else {
        // Changes made while saving stay here, unsaved.
        setSaveMsg(`Saved, but not the changes you made while it was saving: save again to keep them.${drawFailed}`);
      }
      toast("Profile saved.");
      ok = true;
    } catch (e) {
      setSaveMsg(errText(e));
      toast(errText(e));
    }
    setSaving(false);
    return ok;
  };
  // Sync now: save, put the profile on your Silo servers, and they apply it
  // at their next check (within a minute).
  const syncNow = () => apply({ profileId: prof.id, name, before: async () => (dirty ? save() : true) });
  const remove = async () => {
    if (!confirm(`Delete the profile "${prof.name}"?`)) return;
    try {
      await api.del("/api/profiles/" + prof.id);
      setDirty(false);
      toast("Profile deleted.");
      location.hash = "#/profiles";
    } catch (e) {
      toast(errText(e));
    }
  };

  const count = Object.keys(assigned).length;
  const sizeLabel = kit.sizes.find((s) => Math.abs(s.level - level) < 0.001)?.label;
  const pct = Math.round(level * 100);

  return (
    <>
      <a className="back" href="#/profiles">← Profiles</a>
      <div className="phead">
        <div className="grow">
          <input className="field title-input" value={name} maxLength={80} onChange={(e) => change(setName)(e.target.value)} aria-label="Profile name" />
          <div className="meta" style={{ marginTop: 8 }}>
            <span>From <b>{prof.packName || "a pack"}</b></span>
            <span className="dot">{count} badge values</span>
            {prof.packUrl && <span className="dot"><a href={"#/pack/" + encodeURIComponent(prof.packUrl)}>Open the pack</a></span>}
          </div>
        </div>
      </div>
      <div className="layout">
        <div className="stackp">
          <section className="panel">
            <div className="phd"><h2>Look on posters</h2><span className="sub">A preview of a poster in Silo with this profile</span></div>
            <div className="lookbox">
              <div className="stackp" style={{ gap: 6 }}>
                <Poster badges={posterBadges} level={manageSize ? level : 1} title={prof.packName || "Preview"} image={sample?.image} />
                {sample && <span className="muted small" style={{ maxWidth: 210 }}>{posterLabel(sample)}{sample.server ? ` · from ${sample.server}` : ""}</span>}
              </div>
              <div className="lookctl">
                <label className="toggle"><input type="checkbox" checked={manageSize} onChange={(e) => change(setManageSize)(e.target.checked)} /> Set Silo's badge size</label>
                <div className={"sizer" + (manageSize ? "" : " off")}>
                  <div className="slider">
                    <button className="btn sm" disabled={!manageSize || level <= kit.minLevel} onClick={() => change(setLevel)(Math.max(kit.minLevel, +(level - 0.05).toFixed(2)))} aria-label="Smaller">−</button>
                    <input type="range" min={kit.minLevel * 100} max={kit.maxLevel * 100} step={5} value={pct} disabled={!manageSize} onChange={(e) => change(setLevel)(+e.target.value / 100)} aria-label="Badge size" />
                    <button className="btn sm" disabled={!manageSize || level >= kit.maxLevel} onClick={() => change(setLevel)(Math.min(kit.maxLevel, +(level + 0.05).toFixed(2)))} aria-label="Larger">+</button>
                    <span className="val">{pct}%</span>
                  </div>
                  <div className="pills">
                    {kit.sizes.map((s) => (
                      <button key={s.level} className={"pill" + (sizeLabel === s.label ? " on" : "")} disabled={!manageSize} onClick={() => change(setLevel)(s.level)}>{s.label}</button>
                    ))}
                  </div>
                  <p className="muted small" style={{ margin: 0 }}>
                    From 75% up this is Silo's own badge size. Smaller sizes redraw this profile's badge images with smaller artwork; Silo's own text badges stay at 75%.
                  </p>
                </div>
                {!manageSize && <p className="muted small" style={{ margin: 0 }}>Off: Silo keeps whatever badge size it has.</p>}
              </div>
            </div>
            <div className="pickers">
              <h4>{silo.length ? "Poster · from your Silo, or a sample" : "Poster · connect Silo to see your own posters here"}</h4>
              <PosterStrip items={[...silo, ...samples]} pick={sample?.id || ""} onPick={setPosterId} />
            </div>
          </section>

          <BadgeLookPanel look={look} onChange={change(setLook)}
            sample={Object.values(assigned).slice(0, 8).map((a) => ({ ...a, plate: a.plate || choices.find((c) => c.imageURL === a.imageURL)?.plate }))} />

          <section className="panel">
            <div className="phd">
              <h2>Rating badges</h2>
              <label className="toggle"><input type="checkbox" checked={manageRatings} onChange={(e) => change(setManageRatings)(e.target.checked)} /> Set Silo's rating badges</label>
            </div>
            <p className="muted small" style={{ margin: "0 0 8px" }}>
              Ratings beside a logo. Silo fills in each title's score. Pick each site's official logo or the icon mdblist.com uses, both from{" "}
              <a href="https://github.com/jonatronnn/silo-rating-icons" target="_blank" rel="noopener">Silo Rating Icons</a>, or one of{" "}
              <a href="https://kometa.wiki/en/latest/defaults/overlays/ratings/" target="_blank" rel="noopener">Kometa's</a>.
              {!manageRatings && " Off: Silo keeps its rating badges as they are."}
            </p>
            <p className="muted small" style={{ margin: "0 0 12px" }}>
              Silo's posters have these four rating badges only. Metacritic, Letterboxd and Trakt scores from the{" "}
              <a href="https://github.com/jonatronnn/silo-extra-ratings" target="_blank" rel="noopener">Extra Ratings</a> plug-in show on Silo's
              title pages, where the Silo Rating Icons userscript gives them their logos.
            </p>
            <div className={"ratings" + (manageRatings ? "" : " off")}>
              {kit.ratings.map((b) => {
                const r = ratings.find((x) => x.id === b.id)!;
                return (
                  <div className={"rcard" + (r.enabled ? " on" : "")} key={b.id}>
                    <label className="toggle rtitle"><input type="checkbox" disabled={!manageRatings} checked={r.enabled} onChange={(e) => setRating(b.id, { enabled: e.target.checked })} /> {b.label}</label>
                    <div className="logos">
                      {b.logos.map((l) => (
                        <button key={l.key} className={"logo" + (r.logo === l.key ? " on" : "")} disabled={!manageRatings} onClick={() => setRating(b.id, { logo: l.key })}
                          title={`${l.name} · ${l.set === "Kometa" ? "Kometa" : l.set + ", Silo Rating Icons"}`}>
                          <img src={l.url} alt={l.name} loading="lazy" />
                        </button>
                      ))}
                      <button className={"logo txt" + (r.logo === "" ? " on" : "")} disabled={!manageRatings} onClick={() => setRating(b.id, { logo: "" })} title="Silo's own source mark">Silo's own</button>
                    </div>
                    <select className="field" disabled={!manageRatings} value={r.position || b.defaultPosition} onChange={(e) => setRating(b.id, { position: e.target.value })} aria-label={b.label + " position"}>
                      {kit.positions.map((p) => <option key={p.id} value={p.id}>{p.label}</option>)}
                    </select>
                  </div>
                );
              })}
            </div>
          </section>

          <div className="phd" style={{ margin: "4px 0 0" }}>
            <span className="muted small">Pick the badge each Silo value shows. Values left on Silo's own text badge keep Silo's look.</span>
            <label className="toggle"><input type="checkbox" checked={showAll} onChange={(e) => setShowAll(e.target.checked)} /> Show every Silo value</label>
          </div>
          <Values kit={kit} assigned={assigned} suggested={suggested} choices={choices} showAll={showAll} onChange={setValue} look={look}
            onMake={(id, t) => setMaking({ id, label: t.label || t.key, text: textOf(t), parts: partsOf(t.badge, t) })}
            onMakeMany={(badge, ts) => setMany({ title: kit.badges[badge] || badge, items: ts.map((t) => ({ id: badge + "|" + t.key, label: t.label || t.key, text: textOf(t), parts: partsOf(badge, t) })) })}
            placeOf={placeOf} onPlace={(badge, pos) => (setPositions((p) => ({ ...p, [badge]: pos })), touched())} />
        </div>
        <aside className="sidecol">
          <section className="panel">
            <div className="phd"><h2>When Silo applies it</h2></div>
            <div className="stack">
              <label className="toggle"><input type="checkbox" checked={opts.enableBadges} onChange={(e) => change(setOpts)({ ...opts, enableBadges: e.target.checked })} /> Turn on badges that get an image</label>
              <label className="toggle"><input type="checkbox" checked={opts.replaceExisting} onChange={(e) => change(setOpts)({ ...opts, replaceExisting: e.target.checked })} /> Remove images from earlier packs</label>
              <label className="toggle"><input type="checkbox" checked={opts.fillCombined} onChange={(e) => change(setOpts)({ ...opts, fillCombined: e.target.checked })} /> Use the Dolby Vision badge for DV + HDR10</label>
            </div>
          </section>
          <section className="panel">
            <div className="stack">
              <button className="btn primary" onClick={syncNow} disabled={saving}><Icon name="sync" />Sync now</button>
              <button className="btn" onClick={save} disabled={saving}>{saving ? "Saving…" : dirty ? "Save changes" : "Save profile"}</button>
              <button className="btn ghost" onClick={remove}>Delete profile</button>
            </div>
            <p className="muted small" style={{ margin: "10px 0 0" }}>{saveMsg}</p>
          </section>
        </aside>
      </div>
      {element}
      {making && (
        <Suspense fallback={<div className="modal"><div className="sheet"><p className="muted">Opening the badge maker…</p></div></div>}>
          <MakeBadge label={making.label} text={making.text} design={assigned[making.id]?.design}
            neon={/neon/i.test((prof.packName || "") + " " + (prof.packUrl || ""))}
            current={packBadge(assigned[making.id])} parts={making.parts} packUrl={prof.packUrl} packName={prof.packName}
            onDone={(m) => madeBadge(making.id, m)} onClose={() => setMaking(null)} />
        </Suspense>
      )}
      {many && (
        <Suspense fallback={<div className="modal"><div className="sheet"><p className="muted">Opening…</p></div></div>}>
          <MakeMany title={many.title} items={many.items} neon={/neon/i.test((prof.packName || "") + " " + (prof.packUrl || ""))}
            packUrl={prof.packUrl} packName={prof.packName} onDone={madeMany} onClose={() => setMany(null)} />
        </Suspense>
      )}
    </>
  );
}

function Values({ kit, assigned, suggested, choices, showAll, onChange, placeOf, onPlace, look, onMake, onMakeMany }: {
  kit: Kit; assigned: Record<string, Assignment>; suggested: Record<string, string[]>; look: Look | null;
  onMake: (target: string, t: Kit["targets"][number]) => void;
  onMakeMany: (badge: string, ts: Kit["targets"]) => void;
  choices: { name: string; imageURL: string; plate?: Plate }[]; showAll: boolean; onChange: (target: string, imageURL: string) => void;
  placeOf: (badge: string) => string; onPlace: (badge: string, pos: string) => void;
}) {
  // Badges made in this profile, offered on every value.
  const made = [...new Map(Object.values(assigned).filter((a) => isMade(a.imageURL)).map((a) => [a.imageURL, a])).values()];
  const missing = (ts: Kit["targets"]) => ts.filter((t) => !assigned[t.badge + "|" + t.key]);
  const panels = kit.order
    .map((badge) => {
      const list = kit.targets.filter((t) => t.badge === badge && (showAll || assigned[badge + "|" + t.key] || (suggested[badge + "|" + t.key] || []).length));
      if (!list.length) return null;
      return (
        <section className="panel" key={badge}>
          <div className="phd">
            <h2>{kit.badges[badge] || badge}</h2>
            <span className="sub">{list.filter((t) => assigned[badge + "|" + t.key]).length} of {list.length} with an image</span>
            {missing(list).length > 0 && (
              <button className="btn sm" onClick={() => onMakeMany(badge, missing(list))} title="Make the badges this pack lacks, in its style">
                Make the {missing(list).length} missing
              </button>
            )}
            <label className="place">
              <span>Place</span>
              <select className="field" value={placeOf(badge)} onChange={(e) => onPlace(badge, e.target.value)} aria-label={(kit.badges[badge] || badge) + " place on posters"}>
                {kit.positions.map((p) => <option key={p.id} value={p.id}>{p.label}</option>)}
              </select>
            </label>
          </div>
          <div className="vrows">
            {list.map((t) => {
              const id = badge + "|" + t.key, cur = assigned[id];
              const sug = new Set(suggested[id] || []);
              const good = choices.filter((c) => sug.has(c.imageURL)), rest = choices.filter((c) => !sug.has(c.imageURL));
              const known = cur && !isMade(cur.imageURL) && !choices.some((c) => c.imageURL === cur.imageURL);
              return (
                <div className="vrow" key={id}>
                  <span className="vkey">{t.label || t.key}</span>
                  <span className="vimg">
                    {cur ? <img className="bimg" src={artSrc({ ...cur, plate: cur.plate || choices.find((c) => c.imageURL === cur.imageURL)?.plate }, look)} onError={fallback(cur.imageData || cur.imageURL)} alt={cur.name} /> : <span className="ttag" style={{ background: "#2a2233", color: "#d3cfd9" }}>{t.label || t.key}</span>}
                  </span>
                  <select className="field" value={cur ? cur.imageURL : ""} onChange={(e) => onChange(id, e.target.value)} aria-label={"Badge for " + (t.label || t.key)}>
                    <option value="">Silo's own text badge</option>
                    {known && <option value={cur.imageURL}>{cur.name}</option>}
                    {good.length > 0 && <optgroup label="Matches this value">{good.map((c, i) => <option key={i} value={c.imageURL}>{c.name}</option>)}</optgroup>}
                    {made.length > 0 && <optgroup label="Made by you">{made.map((c, i) => <option key={i} value={c.imageURL}>{c.name}</option>)}</optgroup>}
                    {rest.length > 0 && <optgroup label="Other badges in the pack">{rest.map((c, i) => <option key={i} value={c.imageURL}>{c.name}</option>)}</optgroup>}
                  </select>
                  <button className="btn ghost sm vmake" onClick={() => onMake(id, t)} title={(!cur ? "Make a badge for " : isMade(cur.imageURL) ? "Edit the badge made for " : "Edit this badge for ") + (t.label || t.key)}>
                    {cur ? "Edit" : "Make"}
                  </button>
                </div>
              );
            })}
          </div>
        </section>
      );
    })
    .filter(Boolean);
  return panels.length ? <>{panels}</> : <div className="empty">No Silo value has a badge yet. Turn on <b>Show every Silo value</b> to pick some.</div>;
}
