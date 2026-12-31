import { Suspense, lazy, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { errText } from "../../shared/api";
import { Poster, type PosterBadge } from "../../shared/Poster";
import { Icon } from "../../shared/icons";
import { api, dropUnsaved, useApp, useLoad, useUnsaved } from "../state";
import { profileBody, type Assignment, type Kit, type LibraryValue, type Look, type MappingRow, type Pack, type Plate, type Profile, type RatingIconsState, type RatingSetting } from "../types";
import { NeedUser } from "../App";
import { defaultRatings, withPngs, withRatingLogos } from "../svg";
import { useApply } from "../apply";
import { posterLabel, usePosters } from "../posters";
import { PosterStrip } from "../PosterStrip";
import { BadgeLookPanel } from "../LookPanels";
import { ArtImg } from "../ArtImg";
import { isMade, plateOf, useArtRedraw } from "../art";
import { ProfileHistory, type Held } from "../ProfileHistory";
import { pageOnlyOf, placeOf, posterBadgesOf, withLibrary } from "../profileKit";
import type { Made } from "../maker/MakeBadge";
import type { ManyItem } from "../maker/MakeMany";
import type { Design } from "../maker/draw";
import { isKometaURL, kometaFind, kometaURL } from "../maker/kometa";
import type { Part } from "../maker/PackStyle";
import { useDesign } from "../design";
import { ProfileParts } from "../new/ProfileParts";

// The badge maker loads only when it is opened (with its fonts).
const MakeBadge = lazy(() => import("../maker/MakeBadge").then((m) => ({ default: m.MakeBadge })));
const MakeMany = lazy(() => import("../maker/MakeMany").then((m) => ({ default: m.MakeMany })));
// A value's badge from the pack (not one made here), which the maker can start from.
/** madeDesign is a made badge's saved design, when it has one to draw again: not with an uploaded picture (pnm without pic), which is not kept. */
const madeDesign = (d: unknown): Design | null => (d && typeof d === "object" && typeof (d as Design).txt === "string" && typeof (d as Design).pic === "string" && ((d as Design).pic || !(d as Design).pnm) ? (d as Design) : null);
const packBadge = (a?: Assignment) => (a && !isMade(a.imageURL) && /^https?:\/\//i.test(a.imageURL) ? { name: a.name, imageURL: a.imageURL } : undefined);

/** load numbers each time the profile was loaded: going back to a version loads it again. */
type Loaded = { load: number; prof: Profile; kit: Kit; pack: Pack | null; rows: MappingRow[]; lib: Record<string, LibraryValue[]> };

/** logoFor finds a studio's or network's logo through BadgARR (TMDB): its address, or null. */
const logoFor = (badge: string, name: string, tmdb?: string) =>
  api.get<{ image: string }>(`/api/logo?badge=${badge}&name=${encodeURIComponent(name)}${tmdb ? "&tmdb=" + tmdb : ""}`).then((r) => r.image || null, () => null);

export function ProfileEditor({ id, history }: { id: number; history: boolean }) {
  const { me, kit } = useApp();
  const loads = useRef(0);
  const [held, setHeld] = useState<Held[]>([]);
  const { data, error, reload } = useLoad<Loaded>(async () => {
    const [prof, k, lib] = await Promise.all([
      api.get<Profile>("/api/profiles/" + id),
      kit(),
      // The values of the user's Silo libraries (plug-in 0.9.15 and later).
      api.get<{ values: Record<string, LibraryValue[]> }>("/api/library").then((r) => r.values || {}, () => ({})),
    ]);
    let pack: Pack | null = null, rows: MappingRow[] = [];
    if (prof.packUrl) {
      [pack, rows] = await Promise.all([
        api.get<Pack>("/api/pack?url=" + encodeURIComponent(prof.packUrl)).catch(() => null),
        api.post<{ rows: MappingRow[] }>("/api/mapping", { url: prof.packUrl }).then((m) => m.rows).catch(() => []),
      ]);
    }
    return { load: ++loads.current, prof, kit: withLibrary(k, lib, prof.data?.assignments), pack, rows, lib };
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
  return <Editor key={data.load} {...data} history={history} held={held} onBack={(h) => (setHeld(h), reload())} />;
}

function Editor({ prof, kit, pack, rows, lib, history, held, onBack }: Loaded & { history: boolean; held: Held[]; onBack: (held: Held[]) => void }) {
  const { toast } = useApp();
  const isNew = useDesign() === "new";
  const { apply, element } = useApply();
  const { silo, samples, style } = usePosters();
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
  // Rating badges are set on the Rating Icons page; a profile keeps its own
  // only until that page is saved, and they are no longer edited here.
  const [manageRatings] = useState(d.manageRatings);
  const [icons, setIcons] = useState<RatingIconsState | null>(null);
  useEffect(() => {
    let live = true;
    api.get<RatingIconsState>("/api/rating-icons").then((r) => live && setIcons(r), () => undefined);
    return () => {
      live = false;
    };
  }, []);
  const [ratings, setRatings] = useState<RatingSetting[]>(() => {
    const saved = Object.fromEntries((d.ratings || []).map((r) => [r.id, r]));
    return defaultRatings(kit.ratings).map((r) => ({ ...r, ...saved[r.id] }));
  });
  const [positions, setPositions] = useState<Record<string, string>>(d.positions || {});
  const [imageOnly, setImageOnly] = useState<string[]>(d.imageOnly || []);
  const [badgeOn, setBadgeOn] = useState<Record<string, boolean>>(d.badgeOn || {});
  const [order, setOrder] = useState<string[]>(d.order || []);
  /** onBadgeOn sets a badge on, off, or (undefined) back to following its images. */
  const onBadgeOn = (badge: string, on: boolean | undefined) => {
    setBadgeOn((cur) => {
      const next = { ...cur };
      if (on === undefined) delete next[badge];
      else next[badge] = on;
      return next;
    });
    touched();
  };
  const [look, setLook] = useState<Look | null>(d.look || null);
  const [showAll, setShowAll] = useState(false);
  // The value whose badge is being made in the maker.
  const [making, setMaking] = useState<{ id: string; label: string; text: string; parts?: Part[] } | null>(null);
  // The values whose missing badges are being made in one go.
  const [many, setMany] = useState<{ title: string; items: ManyItem[]; recolouring?: boolean } | null>(null);
  useArtRedraw();
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);
  const [saveMsg, setSaveMsg] = useState("Silo servers using this profile pick up changes within a minute.");
  // Every edit counts here, so a save that returns knows whether the profile
  // changed while it ran.
  const edits = useRef(0);
  // The images as last saved, by badge value: a save sends only the ones
  // that changed (sentForSave), as a big profile is megabytes to upload.
  const savedImages = useRef(imagesOf(d.assignments));
  const touched = () => {
    edits.current++;
    setDirty(true);
  };
  const change = <T,>(set: (v: T) => void) => (v: T) => (set(v), touched());

  useUnsaved(dirty, "#/profile/" + prof.id);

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
        // The value's own Kometa logo (a row's Kometa choice).
        const l = kometaFind(target.slice(0, target.indexOf("|")), target.slice(target.indexOf("|") + 1));
        const k = l && kometaURL(l, "badge") === imageURL ? { target, name: l.name + " (Kometa)", imageURL } : null;
        // A badge made for another value can go here too.
        const m = Object.values(cur).find((a) => a.imageURL === imageURL);
        const a = c ? { target, name: c.name, imageURL, plate: c.plate } : k || (m && { ...m, target });
        if (a) next[target] = a; // none when the pack did not load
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
  // How many titles of the user's libraries have each value.
  const counts = useMemo(() => {
    const c: Record<string, LibraryValue> = {};
    for (const [badge, vals] of Object.entries(lib)) for (const v of vals) c[badge + "|" + v.key] = v;
    return c;
  }, [lib]);
  /** makeMany opens the batch maker: languages get their flag, studios and networks their logo (when BadgARR finds one). */
  const makeMany = async (badge: string, ts: Kit["targets"]) => {
    let items: ManyItem[] = ts.map((t) => ({ id: badge + "|" + t.key, label: t.label || t.key, text: textOf(t), parts: partsOf(badge, t) }));
    if (badge === "original_language") {
      const flags = Object.fromEntries((kit.languages || []).map((l) => [l.code, l.flag]));
      items = items.map((it, n) => {
        const code = ts[n].key, flag = flags[code];
        return { ...it, text: code.toUpperCase(), ...(flag ? { pic: "flag:4x3/" + flag, picName: "Flag" } : {}) };
      });
    }
    if (badge === "studio" || badge === "network") {
      toast("Finding the logos…");
      // Kometa's logo first (no key needed), then TMDB's for the rest.
      const kometa = ts.map((t) => kometaFind(badge, t.key));
      const found: (string | null)[] = kometa.map((l) => (l ? kometaURL(l, "logo") : null));
      const rest = ts.map((_, n) => n).filter((n) => !found[n]);
      for (let i = 0; i < rest.length; i += 6) {
        const batch = rest.slice(i, i + 6);
        const got = await Promise.all(batch.map((n) => logoFor(badge, ts[n].key, counts[badge + "|" + ts[n].key]?.tmdb)));
        batch.forEach((n, j) => (found[n] = got[j]));
      }
      items = items.map((it, n) => (found[n] ? { ...it, text: "", pic: found[n]!, picName: (kometa[n] ? kometa[n]!.name : ts[n].key) + " logo" + (kometa[n] ? " (Kometa)" : ""), mono: true } : it));
      const got = found.filter(Boolean).length;
      if (got < ts.length) toast(got ? `Found ${got} of ${ts.length} logos (Kometa's, then TMDB's); the others get their name.` : "No logos found in Kometa's set, nor on TMDB (that needs a TMDB key under Settings › Connections): the badges get their names.");
    }
    setMany({ title: kit.badges[badge] || badge, items });
  };
  /** useKometa gives values Kometa's logo badge (Kometa-Team/Default-Images) as their image. */
  const useKometa = (ids: string[]) => {
    setAssigned((cur) => {
      const next = { ...cur };
      for (const id of ids) {
        const [badge, key] = [id.slice(0, id.indexOf("|")), id.slice(id.indexOf("|") + 1)];
        const l = kometaFind(badge, key);
        if (l && !cur[id]) next[id] = { target: id, name: l.name + " (Kometa)", imageURL: kometaURL(l, "badge") };
      }
      return next;
    });
    touched();
  };
  /** switchKometa replaces the badges of values Kometa has a logo for (made
   * ones or the pack's) with Kometa's, once the person says so. */
  const switchKometa = (badge: string, ids: string[]) => {
    const made = ids.filter((id) => isMade(assigned[id]?.imageURL || "")).length;
    const what = [made ? `${made} you made` : "", ids.length - made ? `${ids.length - made} from the pack` : ""].filter(Boolean).join(" and ");
    if (!confirm(`Switch ${ids.length} ${kit.badges[badge] || badge} badge${ids.length === 1 ? "" : "s"} to Kometa's logos? The ${what} are replaced in this profile. Nothing changes in Silo until you press Save changes.`)) return;
    setAssigned((cur) => {
      const next = { ...cur };
      for (const id of ids) {
        const l = kometaFind(badge, id.slice(id.indexOf("|") + 1));
        if (l) next[id] = { target: id, name: l.name + " (Kometa)", imageURL: kometaURL(l, "badge") };
      }
      return next;
    });
    touched();
  };
  /** kometaOnly leaves a badge only Kometa's logos, once the person says so:
   * the values in logos get theirs, the badges in drop go, and the values
   * without an image are hidden (Hide values without an image). */
  const kometaOnly = (badge: string, logos: string[], drop: string[], pageOnly: boolean) => {
    const name = kit.badges[badge] || badge;
    const fresh = logos.filter((id) => !isKometaURL(assigned[id]?.imageURL || "")).length;
    const made = drop.filter((id) => isMade(assigned[id]?.imageURL || "")).length;
    const kometa = drop.filter((id) => isKometaURL(assigned[id]?.imageURL || "")).length;
    const what = [
      made ? `${made} you made` : "",
      drop.length - made - kometa ? `${drop.length - made - kometa} from the pack` : "",
      kometa ? `${kometa} Kometa logo${kometa === 1 ? " of a value" : "s of values"} your library no longer lists, to make room` : "",
    ].filter(Boolean).join(", ");
    const lines = [
      `• ${logos.length} value${logos.length === 1 ? " shows" : "s show"} Kometa's logo` + (fresh && fresh < logos.length ? ` (${fresh} new)` : ""),
      drop.length ? `• ${drop.length} other badge${drop.length === 1 ? " is" : "s are"} removed (${what})` : "",
      pageOnly ? "• Values without a logo show nothing on title pages" : "• Values without a logo are hidden",
    ].filter(Boolean);
    const limit = pageOnly
      ? `${name} is on title pages only (Rating Icons page), so posters show no ${name.toLowerCase()} text at all.`
      : `Silo keeps 32 images a badge, the hidden ones included, so ${name.toLowerCase()} values rarer than your library's most common still get Silo's text badge.`;
    if (!confirm(`Show only Kometa's logos for ${name}?\n\n${lines.join("\n")}\n\n${limit} Nothing changes in Silo until you press Save changes.`)) return;
    setAssigned((cur) => {
      const next = { ...cur };
      for (const id of drop) delete next[id];
      for (const id of logos) {
        if (isKometaURL(cur[id]?.imageURL || "")) continue;
        const l = kometaFind(badge, id.slice(id.indexOf("|") + 1));
        if (l) next[id] = { target: id, name: l.name + " (Kometa)", imageURL: kometaURL(l, "badge") };
      }
      return next;
    });
    setImageOnly((cur) => [...cur.filter((b) => b !== badge), badge]);
    touched();
  };
  /** recolourMade opens the batch maker on a badge's made badges, to draw them again in new colours. */
  const recolourMade = (badge: string) => {
    const items: ManyItem[] = kit.targets
      .filter((t) => t.badge === badge)
      .flatMap((t) => {
        const a = assigned[badge + "|" + t.key];
        const d = a && isMade(a.imageURL) ? madeDesign(a.design) : null;
        return d ? [{ id: badge + "|" + t.key, label: t.label || t.key, text: d.txt, design: d }] : [];
      });
    if (items.length) setMany({ title: kit.badges[badge] || badge, items, recolouring: true });
  };
  const madeBadge = (target: string, m: Made) => {
    setAssigned((cur) => ({ ...cur, [target]: { target, name: m.name, imageURL: m.imageURL, design: m.design, plate: packPlate } }));
    touched();
    setMaking(null);
  };

  // The poster shows one image per badge, as a title with those values would.
  const placed = (badge: string) => placeOf(kit, positions, badge);
  const pageOnly = pageOnlyOf(icons);
  const posterBadges = posterBadgesOf({ assigned, look, positions, badgeOn, order, manageRatings, ratings }, kit, icons, sample?.ratings);

  const save = async (): Promise<boolean> => {
    setSaving(true);
    let ok = false;
    // Each badge keeps its plate colours from the pack (older profiles have none).
    const list = Object.values(assigned).map((a) => ({ ...a, plate: a.plate || choices.find((c) => c.imageURL === a.imageURL)?.plate }));
    const started = edits.current;
    const failed = await withPngs(list, setSaveMsg);
    try {
      const drawnRatings = manageRatings ? await withRatingLogos(ratings, kit.ratings, setSaveMsg) : ratings;
      const send = sentForSave(list, savedImages.current);
      const kb = Math.round(JSON.stringify(send).length / 1024);
      if (kb > 512) setSaveMsg(`Saving ${(kb / 1024).toFixed(1)} MB of new badge images…`);
      const saved = await api.put<Profile>("/api/profiles/" + prof.id, profileBody(name, prof.packUrl, prof.packName,
        { assignments: send, ...opts, badgeSize: manageSize ? level : 0, manageRatings, ratings: drawnRatings, positions, look, imageOnly, badgeOn, order }));
      savedImages.current = imagesOf(saved.data.assignments);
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
      dropUnsaved();
      toast("Profile deleted.");
      location.hash = "#/profiles";
    } catch (e) {
      toast(errText(e));
    }
  };

  const count = Object.keys(assigned).length;
  const sizeLabel = kit.sizes.find((s) => Math.abs(s.level - level) < 0.001)?.label;
  const pct = Math.round(level * 100);

  // The parts both designs show.
  const sizing = (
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
  );
  const lookPanel = (
    <BadgeLookPanel look={look} onChange={change(setLook)}
      sample={Object.values(assigned).slice(0, 8).map((a) => ({ ...a, plate: a.plate || choices.find((c) => c.imageURL === a.imageURL)?.plate }))} />
  );
  const ratingNote = (
    <section className="panel">
      <div className="phd">
        <h2>Rating badges</h2>
        <a className="btn sm" href="#/ratings"><Icon name="ratings" />Rating Icons</a>
      </div>
      <p className="muted small" style={{ margin: 0 }}>
        {icons?.saved
          ? "Set on the Rating Icons page, for all your Silo servers: IMDb, TMDB and Rotten Tomatoes on posters, and more in Silo's web player."
          : manageRatings
            ? "This profile sets Silo's rating badges until you save the Rating Icons page, which sets them for all your Silo servers."
            : "Choose Silo's rating badges on the Rating Icons page, once for all your Silo servers."}
      </p>
    </section>
  );
  const valuesHead = (
    <div className="phd" style={{ margin: "4px 0 0" }}>
      <span className="muted small">Pick the badge each Silo value shows. Values left on Silo's own text badge keep Silo's look.</span>
      <label className="toggle"><input type="checkbox" checked={showAll} onChange={(e) => setShowAll(e.target.checked)} /> Show every Silo value</label>
    </div>
  );
  const values = (only = "", find = "") => (
    <Values kit={kit} assigned={assigned} suggested={suggested} choices={choices} showAll={showAll} onChange={setValue} look={look}
      onMake={(id, t) => setMaking({ id, label: t.label || t.key, text: textOf(t), parts: partsOf(t.badge, t) })}
      onMakeMany={makeMany} onRecolour={recolourMade} counts={counts}
      onUsePack={(ids) => ids.forEach((id) => setValue(id, suggested[id][0]))}
      onUseKometa={useKometa} onSwitchKometa={switchKometa} onKometaOnly={kometaOnly}
      badgeOn={badgeOn} onBadgeOn={onBadgeOn} enableBadges={opts.enableBadges} pageOnly={pageOnly}
      imageOnly={imageOnly} onImageOnly={(badge, on) => (setImageOnly((cur) => (on ? [...cur.filter((b) => b !== badge), badge] : cur.filter((b) => b !== badge))), touched())}
      placeOf={placed} onPlace={(badge, pos) => (setPositions((p) => ({ ...p, [badge]: pos })), touched())} only={only} find={find} />
  );
  const applyRules = (
    <div className="stack">
      <label className="toggle"><input type="checkbox" checked={opts.enableBadges} onChange={(e) => change(setOpts)({ ...opts, enableBadges: e.target.checked })} /> Turn on badges that get an image</label>
      <label className="toggle"><input type="checkbox" checked={opts.replaceExisting} onChange={(e) => change(setOpts)({ ...opts, replaceExisting: e.target.checked })} /> Remove images from earlier packs</label>
      <label className="toggle"><input type="checkbox" checked={opts.fillCombined} onChange={(e) => change(setOpts)({ ...opts, fillCombined: e.target.checked })} /> Use the Dolby Vision badge for DV + HDR10</label>
    </div>
  );
  const dialogs = (
    <>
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
          <MakeMany title={many.title} items={many.items} recolouring={many.recolouring} neon={/neon/i.test((prof.packName || "") + " " + (prof.packUrl || ""))}
            packUrl={prof.packUrl} packName={prof.packName} onDone={madeMany} onClose={() => setMany(null)} />
        </Suspense>
      )}
    </>
  );

  if (isNew && !history)
    return (
      <>
        <header className="n-hd">
          <a className="n-up" href="#/profiles">‹ Profiles</a>
          <input className="field title-input" value={name} maxLength={80} onChange={(e) => change(setName)(e.target.value)} aria-label="Profile name" />
          <span className="n-sp" />
          {dirty && <span className="n-unsaved">Not saved yet</span>}
          <button className="btn" onClick={save} disabled={saving}>{saving ? "Saving…" : "Save"}</button>
          <button className="btn primary" onClick={syncNow} disabled={saving}><Icon name="sync" />Sync now</button>
        </header>
        <ProfileParts id={prof.id} pct={manageSize ? pct + "%" : "Silo's"}
          badges={kit.order.map((b) => ({ id: b, label: kit.badges[b] || b, list: listed(kit, b, { showAll, assigned, suggested, counts }) })).filter((b) => b.list.length)
            .map((b) => ({ id: b.id, label: b.label, total: b.list.length, has: b.list.filter((t) => assigned[b.id + "|" + t.key]).length }))}
          values={values} valuesHead={valuesHead}
          parts={(go) => ({
            order: <BadgeOrderPanel badges={posterBadges} order={order} onOrder={change(setOrder)} kit={kit} />,
            size: <section className="panel"><div className="phd"><h2>Badge size</h2></div>{sizing}</section>,
            look: lookPanel,
            coverage: <BadgeCoveragePanel lib={lib} assigned={assigned} imageOnly={imageOnly} kit={kit} onGo={go} />,
            more: (
              <>
                <section className="panel"><div className="phd"><h2>When Silo applies it</h2></div>{applyRules}</section>
                {ratingNote}
                <section className="panel">
                  <div className="phd"><h2>This profile</h2></div>
                  <p className="muted small">From {prof.packUrl ? <a href={"#/pack/" + encodeURIComponent(prof.packUrl)}>{prof.packName || "a pack"}</a> : prof.packName || "a pack"}, with {count} badge values.</p>
                  <button className="btn danger" onClick={remove}>Delete profile</button>
                </section>
              </>
            ),
          })}
          preview={
            <>
              <Poster width={300} badges={posterBadges} level={manageSize ? level : 1} silo={sample?.style || style} title={prof.packName || "Preview"} image={sample?.image} wait={!sample} />
              <div className="n-pvside">
                <PosterStrip items={[...silo, ...samples]} pick={sample?.id || ""} onPick={setPosterId} />
                <p className="muted small">{saveMsg}</p>
              </div>
            </>
          } />
        <div className={"n-savebar" + (dirty ? " dirty" : "")}>
          <span>{saving ? "Saving…" : dirty ? "Not saved yet" : "All saved"}</span>
          <button className="btn" onClick={save} disabled={saving || !dirty}>Save</button>
          <button className="btn primary" onClick={syncNow} disabled={saving}>Sync</button>
        </div>
        {dialogs}
      </>
    );

  return (
    <>
      <a className="back" href="#/profiles">← Profiles</a>
      <div className="phead">
        <div className="grow">
          {history ? <h1>{name}</h1> : <input className="field title-input" value={name} maxLength={80} onChange={(e) => change(setName)(e.target.value)} aria-label="Profile name" />}
          <div className="meta" style={{ marginTop: 8 }}>
            <span>From <b>{prof.packName || "a pack"}</b></span>
            <span className="dot">{count} badge values</span>
            {prof.packUrl && <span className="dot"><a href={"#/pack/" + encodeURIComponent(prof.packUrl)}>Open the pack</a></span>}
          </div>
        </div>
      </div>
      <nav className="stabs" aria-label="Profile sections">
        <a href={"#/profile/" + prof.id} className={history ? "" : "on"} aria-current={history ? undefined : "page"}>Badges</a>
        <a href={`#/profile/${prof.id}/history`} className={history ? "on" : ""} aria-current={history ? "page" : undefined}>History</a>
      </nav>
      {history ? <ProfileHistory id={prof.id} kit={kit} icons={icons} dirty={dirty} held={held} onBack={onBack} /> : <div className="layout">
        <div className="stackp">
          <section className="panel">
            <div className="phd"><h2>Look on posters</h2><span className="sub">A preview of a poster in Silo with this profile</span></div>
            <div className="lookbox">
              <div className="stackp" style={{ gap: 6 }}>
                <Poster badges={posterBadges} level={manageSize ? level : 1} silo={sample?.style || style} title={prof.packName || "Preview"} image={sample?.image} wait={!sample} />
                {sample && <span className="muted small" style={{ maxWidth: 210 }}>{posterLabel(sample)}{sample.server ? ` · from ${sample.server}` : ""}</span>}
              </div>
              {sizing}
            </div>
            <div className="pickers">
              <h4>{silo.length ? "Poster · from your Silo, or a sample" : "Poster · connect Silo to see your own posters here"}</h4>
              <PosterStrip items={[...silo, ...samples]} pick={sample?.id || ""} onPick={setPosterId} />
            </div>
          </section>

          <BadgeOrderPanel badges={posterBadges} order={order} onOrder={change(setOrder)} kit={kit} />

          <BadgeCoveragePanel lib={lib} assigned={assigned} imageOnly={imageOnly} kit={kit} />

          {lookPanel}

          {ratingNote}

          {valuesHead}
          {values()}
        </div>
        <aside className="sidecol">
          <section className="panel">
            <div className="phd"><h2>When Silo applies it</h2></div>
            {applyRules}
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
      </div>}
      {dialogs}
    </>
  );
}

/** listed is the values of a badge the profile page lists. */
function listed(kit: Kit, badge: string, { showAll, assigned, suggested, counts }: {
  showAll: boolean; assigned: Record<string, Assignment>; suggested: Record<string, string[]>; counts: Record<string, LibraryValue>;
}) {
  return kit.targets.filter((t) => {
    const id = badge + "|" + t.key;
    return t.badge === badge && (showAll || badge === "show_status" || assigned[id] || (suggested[id] || []).length || counts[id]);
  });
}

function Values({ kit, assigned, suggested, choices, showAll, onChange, placeOf, onPlace, look, onMake, onMakeMany, onRecolour, counts, imageOnly, onImageOnly, onUsePack, onUseKometa, onSwitchKometa, onKometaOnly, badgeOn, onBadgeOn, enableBadges, pageOnly, only = "", find = "" }: {
  kit: Kit; assigned: Record<string, Assignment>; suggested: Record<string, string[]>; look: Look | null;
  counts: Record<string, LibraryValue>;
  imageOnly: string[]; onImageOnly: (badge: string, on: boolean) => void;
  onUsePack: (targets: string[]) => void;
  onUseKometa: (targets: string[]) => void;
  onSwitchKometa: (badge: string, targets: string[]) => void;
  onKometaOnly: (badge: string, logos: string[], drop: string[], pageOnly: boolean) => void;
  badgeOn: Record<string, boolean>; onBadgeOn: (badge: string, on: boolean | undefined) => void; enableBadges: boolean;
  pageOnly: string[];
  onMake: (target: string, t: Kit["targets"][number]) => void;
  onMakeMany: (badge: string, ts: Kit["targets"]) => void;
  onRecolour: (badge: string) => void;
  choices: { name: string; imageURL: string; plate?: Plate }[]; showAll: boolean; onChange: (target: string, imageURL: string) => void;
  placeOf: (badge: string) => string; onPlace: (badge: string, pos: string) => void;
  /** Lists only this badge, and only the values with this text in their name. */
  only?: string; find?: string;
}) {
  // Badges made in this profile, offered on every value.
  const made = [...new Map(Object.values(assigned).filter((a) => isMade(a.imageURL)).map((a) => [a.imageURL, a])).values()];
  const most = kit.maxValueImages || 32;
  // Silo keeps at most 32 images a badge, counting every image the profile
  // has for it: "Make the missing" (and Use the pack's, Use Kometa's) makes up to that.
  const imagesOf = (badge: string) => Object.keys(assigned).filter((id) => id.startsWith(badge + "|")).length;
  const missing = (ts: Kit["targets"]) => {
    if (!ts.length) return ts;
    const room = Math.max(0, most - imagesOf(ts[0].badge));
    return ts.filter((t) => !assigned[t.badge + "|" + t.key]).slice(0, room);
  };
  const wanted = find.trim().toLowerCase();
  const panels = kit.order
    .filter((badge) => !only || badge === only)
    .map((badge) => {
      // Show status has four values and packs rarely have them: always listed.
      let list = listed(kit, badge, { showAll, assigned, suggested, counts });
      // The open badges list the values with images, then the library's most common.
      if (kit.open?.[badge]) {
        const n = (t: Kit["targets"][number]) => (assigned[badge + "|" + t.key] ? 1e9 : 0) + (counts[badge + "|" + t.key]?.count || 0);
        list = [...list].sort((a, b) => n(b) - n(a));
      }
      if (wanted) list = list.filter((t) => `${t.label || ""} ${t.key}`.toLowerCase().includes(wanted));
      if (!list.length) return null;
      // Values with an image that the library no longer lists (its most common
      // values change as it grows): still sent to Silo, so shown and counted.
      const reported = Object.keys(counts).some((k) => k.startsWith(badge + "|"));
      const gone = (key: string) => !!(kit.open?.[badge] && reported && assigned[badge + "|" + key] && !counts[badge + "|" + key]);
      const goneN = list.filter((t) => gone(t.key)).length;
      return (
        <section className="panel" key={badge} id={"badge-" + badge}>
          <div className="phd">
            <h2>{kit.badges[badge] || badge}</h2>
            <span className="sub">
              {list.filter((t) => assigned[badge + "|" + t.key]).length} of {list.length} with an image
              {goneN > 0 && ` · ${goneN} no longer listed by your library`}
            </span>
            {(() => {
              // Values the pack has a badge for (a streaming service's logo for a network) that have none yet.
              const ids = missing(list).map((t) => badge + "|" + t.key).filter((id) => (suggested[id] || []).length);
              return ids.length > 0 && (
                <button className="btn sm" onClick={() => onUsePack(ids)} title="Give these values the pack's own matching badges">
                  Use the pack's {ids.length}
                </button>
              );
            })()}
            {(badge === "studio" || badge === "network") && (() => {
              // Values without an image that Kometa has a logo badge for.
              const ids = missing(list).filter((t) => kometaFind(badge, t.key)).map((t) => badge + "|" + t.key);
              return ids.length > 0 && (
                <button className="btn sm" onClick={() => onUseKometa(ids)} title="Give these values Kometa's logo badges (Kometa-Team/Default-Images, loaded from GitHub)">
                  Use Kometa's {ids.length}
                </button>
              );
            })()}
            {(badge === "studio" || badge === "network") && (() => {
              // Values with a badge (made or the pack's) that Kometa has a logo for.
              const ids = list.filter((t) => {
                const a = assigned[badge + "|" + t.key];
                return a && !isKometaURL(a.imageURL) && kometaFind(badge, t.key);
              }).map((t) => badge + "|" + t.key);
              return ids.length > 0 && (
                <button className="btn sm ghost" onClick={() => onSwitchKometa(badge, ids)} title="Replace these values' badges (made or from the pack) with Kometa's logo badges">
                  Switch to Kometa's {ids.length}
                </button>
              );
            })()}
            {(badge === "studio" || badge === "network") && (() => {
              // Only Kometa's logos: the values Kometa has one for get it, every
              // other badge goes, and the values without one are hidden. The
              // library's values come first (on posters each takes one of
              // Silo's 32, a logo or a hidden one); values it doesn't list
              // (rarer) get a logo only while there is room left. On title
              // pages only nothing needs hiding, so logos take every place.
              const po = pageOnly.includes(badge);
              const byCount = [...list].sort((a, b) => (counts[badge + "|" + b.key]?.count || 0) - (counts[badge + "|" + a.key]?.count || 0));
              const listed = byCount.filter((t) => counts[badge + "|" + t.key]);
              const listedLogos = listed.filter((t) => kometaFind(badge, t.key));
              const rare = byCount.filter((t) => !counts[badge + "|" + t.key] && kometaFind(badge, t.key)).slice(0, Math.max(0, most - (po ? listedLogos.length : listed.length)));
              const logos = [...listedLogos, ...rare].slice(0, most).map((t) => badge + "|" + t.key);
              const keep = new Set(logos);
              const drop = Object.keys(assigned).filter((id) => id.startsWith(badge + "|") && !keep.has(id));
              const changes = logos.some((id) => !isKometaURL(assigned[id]?.imageURL || "")) || drop.length > 0 || (!po && !imageOnly.includes(badge));
              return logos.length > 0 && changes && (
                <button className="btn sm ghost" onClick={() => onKometaOnly(badge, logos, drop, po)} title="Show only Kometa's logo badges: values Kometa has a logo for get it, the other badges are removed, and values without an image are hidden">
                  Kometa logos only
                </button>
              );
            })()}
            {missing(list).length > 0 && (
              <button className="btn sm" onClick={() => onMakeMany(badge, missing(list))} title="Make the badges this pack lacks, in its style">
                Make the {missing(list).length} missing
              </button>
            )}
            {(() => {
              // Badges made here (by Make the missing or one by one) can be drawn again in other colours.
              const n = kit.targets.filter((t) => t.badge === badge && isMade(assigned[badge + "|" + t.key]?.imageURL || "") && madeDesign(assigned[badge + "|" + t.key]?.design)).length;
              return n > 0 && (
                <button className="btn sm ghost" onClick={() => onRecolour(badge)} title="Draw the badges made in this profile again in other colours">
                  Recolour {n} made
                </button>
              );
            })()}
            {kit.open?.[badge] && !pageOnly.includes(badge) && (
              <label className="toggle small" title="Silo draws its text badge for a value without an image. With this on, your library's other common values get an invisible image instead, so only the values with an image show (up to 32 a badge; rarer values keep the text). Needs the BadgARR plug-in 0.9.16 or later.">
                <input type="checkbox" checked={imageOnly.includes(badge)} onChange={(e) => onImageOnly(badge, e.target.checked)} /> Hide values without an image
              </label>
            )}
            {pageOnly.includes(badge) ? (
              <a className="place" href="#/ratings" title="Set on the Rating Icons page: off on Silo's posters, shown with its logo in the badge row of the web player's title pages">
                <span>In Silo</span>
                <span className="muted small">Title pages only</span>
              </a>
            ) : (
              <OnInSilo badge={badge} label={kit.badges[badge] || badge} badgeOn={badgeOn} onBadgeOn={onBadgeOn}
                auto={enableBadges && list.some((t) => assigned[badge + "|" + t.key]) ? "On (it has images)" : "As Silo has it"} />
            )}
            <label className="place">
              <span>Place</span>
              <select className="field" value={placeOf(badge)} onChange={(e) => onPlace(badge, e.target.value)} aria-label={(kit.badges[badge] || badge) + " place on posters"}>
                {kit.positions.map((p) => <option key={p.id} value={p.id}>{p.label}</option>)}
              </select>
            </label>
          </div>
          <div className={"vrows" + (badgeOn[badge] === false ? " off" : "")}>
            {list.map((t) => {
              const id = badge + "|" + t.key, cur = assigned[id];
              const sug = new Set(suggested[id] || []);
              const fromPack = cur && choices.find((c) => c.imageURL === cur.imageURL);
              const known = cur && !isMade(cur.imageURL) && !fromPack;
              const kl = badge === "studio" || badge === "network" ? kometaFind(badge, t.key) : null;
              const kometa = kl ? kometaURL(kl, "badge") : "";
              return (
                <div className="vrow" key={id}>
                  <span className="vkey" title={t.label || t.key}>
                    <span className="vname">{t.label || t.key}</span>
                    {(counts[id] || gone(t.key) || (badge === "original_language" && t.label && t.label !== t.key)) && (
                      <span className="vsub">
                        {[badge === "original_language" && t.label !== t.key ? t.key : "", counts[id] ? `${counts[id].count} title${counts[id].count === 1 ? "" : "s"}` : "", gone(t.key) ? "no longer listed" : ""].filter(Boolean).join(" · ")}
                      </span>
                    )}
                  </span>
                  <span className="vimg">
                    {cur ? <ArtImg a={{ ...cur, plate: cur.plate || fromPack?.plate }} look={look} /> : <span className="ttag" style={{ background: "#2a2233", color: "#d3cfd9" }}>{t.label || t.key}</span>}
                  </span>
                  <BadgeMenu label={"Badge for " + (t.label || t.key)} value={cur?.imageURL || ""} name={fromPack?.name || cur?.name || ""} onPick={(url) => onChange(id, url)}>
                    {() => {
                      const good = choices.filter((c) => sug.has(c.imageURL)), rest = choices.filter((c) => !sug.has(c.imageURL));
                      return (
                        <>
                          {known && <option value={cur.imageURL}>{cur.name}</option>}
                          {good.length > 0 && <optgroup label="Matches this value">{good.map((c, i) => <option key={i} value={c.imageURL}>{c.name}</option>)}</optgroup>}
                          {made.length > 0 && <optgroup label="Made by you">{made.map((c, i) => <option key={i} value={c.imageURL}>{c.name}</option>)}</optgroup>}
                          {rest.length > 0 && <optgroup label="Other badges in the pack">{rest.map((c, i) => <option key={i} value={c.imageURL}>{c.name}</option>)}</optgroup>}
                          {kl && cur?.imageURL !== kometa && <optgroup label="Kometa's logo"><option value={kometa}>{kl.name} (Kometa)</option></optgroup>}
                        </>
                      );
                    }}
                  </BadgeMenu>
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
  if (wanted || only) return panels.length ? <>{panels}</> : <div className="empty">{wanted ? "No badge with that name." : "Nothing here yet. Turn on Show every Silo value to pick some."}</div>;
  const noLibrary = !Object.keys(counts).length && (
    <p className="muted small" style={{ margin: 0 }}>
      Studio and Network list your Silo's own studios and networks, with the number of titles: the BadgARR plug-in 0.9.15 or later sends them with its poster samples.
    </p>
  );
  // Silo's badges with no value images: only on or off.
  const switches = (kit.switches || []).filter((b) => kit.badges[b]);
  const others = switches.length > 0 && (
    <section className="panel" key="switches">
      <div className="phd">
        <h2>Other Silo badges</h2>
        <span className="sub">No images: Silo draws them itself</span>
      </div>
      <div className="vrows">
        {switches.map((b) => (
          <div className="vrow vswitch" key={b}>
            <span className="vkey"><span className="vname">{kit.badges[b]}</span></span>
            <OnInSilo badge={b} label={kit.badges[b]} badgeOn={badgeOn} onBadgeOn={onBadgeOn} auto="As Silo has it" />
          </div>
        ))}
      </div>
    </section>
  );
  return panels.length ? <>{panels}{others}{noLibrary}</> : <><div className="empty">No Silo value has a badge yet. Turn on <b>Show every Silo value</b> to pick some.</div>{others}{noLibrary}</>;
}

/** BadgeMenu picks the badge a value shows. Until it is used it lists only
 * the one picked now: a big pack's hundreds of badges, in every row of a big
 * profile, made the page slow. */
function BadgeMenu({ label, value, name, onPick, children }: { label: string; value: string; name: string; onPick: (url: string) => void; children: () => ReactNode }) {
  const [used, setUsed] = useState(false);
  const use = () => setUsed(true);
  return (
    <select className="field" value={value} onPointerDown={use} onFocus={use} onChange={(e) => onPick(e.target.value)} aria-label={label}>
      <option value="">Silo's own text badge</option>
      {used ? children() : value && <option value={value}>{name}</option>}
    </select>
  );
}

/** OnInSilo turns a badge on or off in Silo, or leaves it to follow its images (auto names what that does). */
function OnInSilo({ badge, label, badgeOn, onBadgeOn, auto }: {
  badge: string; label: string; badgeOn: Record<string, boolean>; onBadgeOn: (badge: string, on: boolean | undefined) => void; auto: string;
}) {
  const value = badge in badgeOn ? (badgeOn[badge] ? "on" : "off") : "";
  return (
    <label className="place">
      <span>In Silo</span>
      <select className={"field" + (value === "off" ? " off" : "")} value={value} aria-label={label + " on or off in Silo"}
        onChange={(e) => onBadgeOn(badge, e.target.value === "" ? undefined : e.target.value === "on")}>
        <option value="">{auto}</option>
        <option value="on">On</option>
        <option value="off">Off</option>
      </select>
    </label>
  );
}

// Silo's places, as the poster draws them (Poster.tsx); a stored top-right
// badge sits on the right edge.
const ORDER_SPOTS = ["top-left", "left-edge", "bottom-left", "right-edge", "bottom-right"];
const spotOf = (p?: string) => (p === "top-right" ? "right-edge" : p && ORDER_SPOTS.includes(p) ? p : "top-left");

/** BadgeOrderPanel orders the badges that share a corner or an edge, top to
 * bottom, as Silo's own order list does. badges come sorted by the order. */
function BadgeOrderPanel({ badges, order, onOrder, kit }: { badges: PosterBadge[]; order: string[]; onOrder: (o: string[]) => void; kit: Kit }) {
  const groups = ORDER_SPOTS.map((spot) => [spot, badges.filter((b) => spotOf(b.position) === spot)] as const);
  const name = (b: PosterBadge) => kit.badges[b.key] || kit.ratings.find((r) => r.id === b.key)?.label.replace(/ \(.*\)$/, "") || b.text || b.key;
  const move = (spot: string, i: number, by: number) => {
    const ids = groups.flatMap(([s, list]) => {
      const keys = list.map((b) => b.key);
      if (s === spot) [keys[i], keys[i + by]] = [keys[i + by], keys[i]];
      return keys;
    });
    // Badges not shown now (turned off, or no image) keep their rank after.
    onOrder([...ids, ...order.filter((id) => !ids.includes(id))].slice(0, 64));
  };
  // Sent whole: an empty order leaves Silo's as an earlier sync set it.
  const own = [...kit.order, ...kit.ratings.map((r) => r.id)];
  return (
    <section className="panel">
      <div className="phd">
        <h2>Badge order</h2>
        <span className="sub">Top to bottom where badges share a corner or an edge</span>
        {order.length > 0 && order.join() !== own.join() && <button className="btn ghost sm" onClick={() => onOrder(own)} title="Back to Silo's own order">Silo's order</button>}
      </div>
      {/* Laid out like the poster: the left side, then the right one. */}
      <div className="order-groups">
        {groups.map(([spot, list]) => {
          const cap = spot.endsWith("-edge") ? 4 : 3;
          return (
            <div className={"order-group og-" + spot} key={spot}>
              <h4>
                {kit.positions.find((p) => p.id === spot)?.label || spot}
                <span className="muted"> · {list.length ? `${list.length} badge${list.length > 1 ? "s" : ""}, shows ${cap}` : "none"}</span>
              </h4>
              {list.length === 0 ? (
                <p className="muted small order-none">No badge here. A badge's Place puts it here.</p>
              ) : (
                <ol>
                  {list.map((b, i) => (
                    <li key={b.key} className={i >= cap ? "over" : ""}>
                      <span className="order-n">{i + 1}</span>
                      <span className="order-img">{b.image ? <img src={b.image} alt="" /> : <span className="ttag">{b.text}</span>}</span>
                      <span className="order-name">{name(b)}</span>
                      <button className="btn sm" disabled={i === 0} onClick={() => move(spot, i, -1)} aria-label={"Move " + name(b) + " up"} title="Up">▲</button>
                      <button className="btn sm" disabled={i === list.length - 1} onClick={() => move(spot, i, 1)} aria-label={"Move " + name(b) + " down"} title="Down">▼</button>
                    </li>
                  ))}
                </ol>
              )}
            </div>
          );
        })}
        <div className="order-group og-top-right">
          <h4>Top right<span className="muted"> · Silo's own</span></h4>
          <p className="muted small order-none">Silo keeps this corner for its watched mark and episode count.</p>
        </div>
      </div>
      <p className="muted small" style={{ margin: "10px 0 0" }}>
        Silo shows at most 3 badges in a corner and 4 on an edge, counting only the ones a title has a value for, so the first ones win. Needs the BadgARR plug-in 0.9.22 or later.
      </p>
    </section>
  );
}

// KEEP, as an image, asks the server to keep the one saved for that badge
// value (sync.go, keepImage).
const KEEP = "badgarr:keep";
type SavedImage = { imageURL: string; imageData?: string; design?: string };

function imagesOf(list: Assignment[]): Map<string, SavedImage> {
  return new Map(list.map((a) => [a.target, { imageURL: a.imageURL, imageData: a.imageData, design: a.design === undefined ? undefined : JSON.stringify(a.design) }]));
}

/** sentForSave is the assignments to send: the images (data: addresses, and
 * made badges' settings) unchanged since the last save become KEEP. */
function sentForSave(list: Assignment[], saved: Map<string, SavedImage>): Assignment[] {
  return list.map((a) => {
    const s = saved.get(a.target);
    if (!s) return a;
    const out: Assignment = { ...a };
    if (a.imageURL.startsWith("data:") && a.imageURL === s.imageURL) out.imageURL = KEEP;
    if (a.imageData && a.imageData === s.imageData) out.imageData = KEEP;
    if (a.design !== undefined && s.design !== undefined && JSON.stringify(a.design) === s.design) out.design = KEEP;
    return out;
  });
}

/** showPanel moves to a badge's panel further down the page. */
const showPanel = (badge: string) => document.getElementById("badge-" + badge)?.scrollIntoView({ behavior: "smooth", block: "start" });

/** BadgeCoveragePanel: for each badge whose values come from your library
 * (age rating, language, studio, network), how many of the values your
 * titles have get an image, and how many titles that covers. The others
 * show Silo's text badge, or nothing when the badge hides values without an
 * image (up to Silo's 32 a badge). */
function BadgeCoveragePanel({ lib, assigned, imageOnly, kit, onGo = showPanel }: {
  lib: Record<string, LibraryValue[]>; assigned: Record<string, Assignment>; imageOnly: string[]; kit: Kit; onGo?: (badge: string) => void;
}) {
  const most = kit.maxValueImages || 32;
  const rows = Object.entries(lib)
    .filter(([, vals]) => vals.length > 0)
    .map(([badge, vals]) => {
      const has = vals.filter((v) => assigned[badge + "|" + v.key]);
      const titles = vals.reduce((n, v) => n + v.count, 0);
      const covered = has.reduce((n, v) => n + v.count, 0);
      const rest = vals.length - has.length;
      const hidden = imageOnly.includes(badge) ? Math.min(rest, Math.max(0, most - has.length)) : 0;
      return { badge, total: vals.length, has: has.length, titles, covered, hidden, text: rest - hidden };
    });
  return (
    <section className="panel">
      <div className="phd"><h2>Badge coverage</h2><span className="sub">The values your Silo library has</span></div>
      {rows.length === 0 ? (
        <p className="muted small" style={{ margin: 0 }}>Your Silo's library values show here once the BadgARR plug-in (0.9.15 or later) has sent them.</p>
      ) : (
        <div className="cov">
          <table className="coverage">
            <thead><tr><th>Badge</th><th>Values with an image</th><th>Titles</th><th>The others</th><th /></tr></thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.badge}>
                  <td>{kit.badges[r.badge] || r.badge}</td>
                  <td><span className="cov-bar"><i style={{ width: `${r.total ? (100 * r.has) / r.total : 0}%` }} /></span> {r.has} of {r.total}</td>
                  <td>{r.titles ? Math.round((100 * r.covered) / r.titles) : 0}%</td>
                  <td className="muted small">{[r.text && `${r.text} show Silo's text`, r.hidden && `${r.hidden} hidden`].filter(Boolean).join(", ") || "None"}</td>
                  <td><button className="btn sm" onClick={() => onGo(r.badge)}>Go to</button></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
