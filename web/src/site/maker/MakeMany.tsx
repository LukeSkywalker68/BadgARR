import { useEffect, useMemo, useRef, useState } from "react";
import "./fonts";
import { DEFAULT, PRESETS, withPreset, type Design } from "./draw";
import { PLAIN, WHOLE, joinSource, renderDesign } from "./library";
import type { Made } from "./MakeBadge";
import type { Part } from "./PackStyle";
import { TEMPLATES, packLook, templateFor } from "./templates";

/** A value that gets a badge: its key, its label and the badges it can be joined from. */
export type ManyItem = { id: string; label: string; text: string; parts?: Part[] };

const MAX_DATA = 2 << 20;

/** MakeMany makes the badges a pack lacks in one go, after FR Badges' style
 * packs ("one look, applied to every badge you pick"): each value's badge is
 * the pack's own badges joined, the creator's template, or one look. */
export function MakeMany({ title, items, neon, packUrl, packName, onDone, onClose }: {
  title: string; // the Silo badge, such as "HDR / Dolby Vision"
  items: ManyItem[];
  neon?: boolean;
  packUrl?: string;
  packName?: string;
  onDone: (made: Record<string, Made>) => void;
  onClose: () => void;
}) {
  const mine = templateFor(packUrl, packName);
  const fallbackLook = packLook(packName) || (neon ? "Neon text" : "Glass");
  const anyJoin = items.some((i) => i.parts && i.parts.length > 1);
  // "best": joined where the pack has the parts, else the pack's template, else its look.
  const [how, setHow] = useState("best");
  const [on, setOn] = useState<Record<string, boolean>>(() => Object.fromEntries(items.map((i) => [i.id, true])));
  const [words, setWords] = useState<Record<string, { main: string; sub: string }>>(() => Object.fromEntries(items.map((i) => [i.id, { main: i.text, sub: "" }])));
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  useEffect(() => {
    const key = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    document.addEventListener("keydown", key);
    return () => document.removeEventListener("keydown", key);
  }, [onClose]);

  /** designOf gives an item's design for the chosen way, and what that way is called. */
  const designOf = (i: ManyItem): [Design, string] => {
    const w = words[i.id];
    const joinable = i.parts && i.parts.length > 1;
    const join = (): [Design, string] => [{ ...DEFAULT, ...PLAIN, ...WHOLE, pic: joinSource(i.parts!.map((p) => p.url)), pnm: i.parts!.map((p) => p.name).join(" + ") } as Design, "pack's badges joined"];
    const tpl = (id: string): [Design, string] => [{ ...DEFAULT, tpl: id, txt: w.main, t2: w.sub }, (TEMPLATES.find((t) => t.id === id)?.name || "") + " template"];
    const look = (n: string): [Design, string] => [withPreset({ ...DEFAULT, txt: w.main, t2: w.sub }, PRESETS.find((p) => p.n === n) || PRESETS[0]), n + " look"];
    if (how === "best") return joinable ? join() : mine ? tpl(mine.id) : look(fallbackLook);
    if (how === "join") return joinable ? join() : mine ? tpl(mine.id) : look(fallbackLook);
    if (how.startsWith("tpl:")) return tpl(how.slice(4));
    return look(how.slice(5));
  };

  const make = async () => {
    setBusy(true);
    setErr("");
    const made: Record<string, Made> = {};
    try {
      for (const i of items) {
        if (!on[i.id]) continue;
        const [d] = designOf(i);
        const uri = (await renderDesign(d)).toDataURL("image/png");
        if (uri.length > MAX_DATA) throw new Error(`${i.label}: this badge is too large (over 2 MB).`);
        made[i.id] = { name: d.pic.startsWith("join:") ? d.pnm : (d.txt + (d.t2 ? " " + d.t2 : "")).trim() || i.label, imageURL: uri, design: d };
      }
      onDone(made);
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
      setBusy(false);
    }
  };
  const count = items.filter((i) => on[i.id]).length;

  return (
    <div className="modal" role="dialog" aria-modal="true" aria-label={"Make the missing badges for " + title} onClick={(e) => e.target === e.currentTarget && onClose()}>
      <div className="maker">
        <div className="mk-head">
          <div className="grow">
            <h2>Make the missing badges</h2>
            <p className="muted small">
              For <b>{title}</b>{packName ? <> in <b>{packName}</b></> : null}. One way for every badge you pick, like the <a href="https://farizmohd70.github.io/FR-Badges/make.html?tab=style" target="_blank" rel="noopener">FR Badges style packs</a>. Each one can be changed afterwards with Edit.
            </p>
          </div>
          <button className="btn ghost sm" onClick={onClose} aria-label="Close">Close</button>
        </div>

        <label className="mk-how">
          <span className="mk-l">Make them with</span>
          <select className="field" value={how} onChange={(e) => setHow(e.target.value)}>
            <option value="best">The best match for each{anyJoin ? " (joined where the pack has the parts)" : ""}</option>
            {anyJoin && <option value="join">The pack's own badges, joined</option>}
            <optgroup label="Creator templates">
              {TEMPLATES.map((t) => <option key={t.id} value={"tpl:" + t.id}>{t.by} · {t.name}{t === mine ? " (this pack)" : ""}</option>)}
            </optgroup>
            <optgroup label="Looks">
              {PRESETS.map((p) => <option key={p.n} value={"look:" + p.n}>{p.n}{p.n === packLook(packName) ? " (this pack)" : ""}</option>)}
            </optgroup>
          </select>
        </label>

        <div className="mk-many">
          {items.map((i) => {
            const [d, way] = designOf(i);
            const joined = d.pic.startsWith("join:");
            return (
              <div key={i.id} className={"mk-item" + (on[i.id] ? "" : " off")}>
                <label className="mk-check"><input type="checkbox" checked={!!on[i.id]} onChange={(e) => setOn({ ...on, [i.id]: e.target.checked })} /> <b>{i.label}</b></label>
                <Preview d={d} />
                <div className="mk-itemwords">
                  {joined ? (
                    <span className="muted small">{i.parts!.map((p) => p.name).join(" + ")}, joined</span>
                  ) : (
                    <>
                      <input className="field" value={words[i.id].main} maxLength={40} aria-label={i.label + " text"} onChange={(e) => setWords({ ...words, [i.id]: { ...words[i.id], main: e.target.value } })} />
                      <input className="field" value={words[i.id].sub} maxLength={40} placeholder="Second text" aria-label={i.label + " second text"} onChange={(e) => setWords({ ...words, [i.id]: { ...words[i.id], sub: e.target.value } })} />
                    </>
                  )}
                  {!joined && <span className="muted small">With the {way}</span>}
                </div>
              </div>
            );
          })}
        </div>

        {err && <div className="msg bad">{err}</div>}
        <div className="mk-foot">
          <span className="muted small grow">The badges are kept in the profile. Save the profile to send them to Silo.</span>
          <button className="btn" onClick={onClose}>Cancel</button>
          <button className="btn primary" onClick={make} disabled={busy || !count}>{busy ? "Making…" : `Make ${count} badge${count === 1 ? "" : "s"}`}</button>
        </div>
      </div>
    </div>
  );
}

/** Preview draws one design, redrawing when it changes. */
function Preview({ d }: { d: Design }) {
  const ref = useRef<HTMLCanvasElement>(null);
  const key = useMemo(() => JSON.stringify(d), [d]);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let live = true;
    setFailed(false);
    renderDesign(d)
      .then((cv) => {
        const el = ref.current;
        if (!live || !el) return;
        el.width = cv.width;
        el.height = cv.height;
        el.getContext("2d")!.drawImage(cv, 0, 0);
      })
      .catch(() => live && setFailed(true));
    return () => {
      live = false;
    };
  }, [key]); // the design's contents, not its identity
  return <div className="mk-prev">{failed ? <span className="muted small">Could not load</span> : <canvas ref={ref} />}</div>;
}
