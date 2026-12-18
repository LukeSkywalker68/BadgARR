import { useEffect, useMemo, useRef, useState } from "react";
import "./fonts";
import { DEFAULT, PRESETS, withPreset, type Design } from "./draw";
import { PLAIN, WHOLE, joinSource, renderDesign } from "./library";
import type { Made } from "./MakeBadge";
import type { Part } from "./PackStyle";
import { TEMPLATES, packLook, templateFor } from "./templates";

/** A value that gets a badge: its key, its label and the badges it can be joined from.
 * pic is a picture beside the text (a flag, "flag:4x3/gb") or a logo; mono draws
 * the picture in one colour (white, or black on a light look), as a logo on a badge. */
export type ManyItem = { id: string; label: string; text: string; parts?: Part[]; pic?: string; picName?: string; mono?: boolean };

/** light says whether a look's plate is light, so a one-colour logo is drawn dark on it. */
function light(d: Design) {
  const m = /^#([0-9a-f]{6})$/i.exec(d.bg1 || "");
  if (!m || d.bgo < 50) return false;
  const n = Number.parseInt(m[1], 16), [r, g, b] = [n >> 16, (n >> 8) & 255, n & 255];
  return 0.2126 * r + 0.7152 * g + 0.0722 * b > 160;
}

const MAX_DATA = 2 << 20;

/** MakeMany makes the badges a pack lacks in one go (onDone gets them; the
 * dialog then closes itself), after FR Badges' style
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
  // Closing the dialog stops a batch still being made: nothing more is kept.
  const closed = useRef(false);
  const close = () => {
    closed.current = true;
    onClose();
  };

  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      closed.current = true;
      onClose();
    };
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
    // A picture goes on the pack's look: templates draw words only.
    const pictured = ([d, way]: [Design, string]): [Design, string] => {
      if (!i.pic) return [d, way];
      if (d.tpl) [d, way] = look(fallbackLook);
      const tint = i.mono ? { ptn: 100, ptc: light(d) ? "#13161b" : "#ffffff" } : {};
      return [{ ...d, pic: i.pic, pnm: i.picName || "", ...tint }, way + (i.mono ? ", with the logo" : ", with the flag")];
    };
    if (how === "best" || how === "join") return pictured(joinable ? join() : mine ? tpl(mine.id) : look(fallbackLook));
    if (how.startsWith("tpl:")) return pictured(tpl(how.slice(4)));
    return pictured(look(how.slice(5)));
  };

  /** make draws every ticked badge. One that cannot be made does not stop
   * the others: those are kept, and the dialog stays open for the rest. */
  const make = async () => {
    setBusy(true);
    setErr("");
    const made: Record<string, Made> = {}, failed: string[] = [];
    for (const i of items) {
      if (!on[i.id]) continue;
      if (closed.current) return;
      try {
        const [d] = designOf(i);
        const uri = (await renderDesign(d)).toDataURL("image/png");
        if (uri.length > MAX_DATA) throw new Error("This badge is too large (over 2 MB).");
        made[i.id] = { name: d.pic.startsWith("join:") ? d.pnm : (d.txt + (d.t2 ? " " + d.t2 : "")).trim() || i.label, imageURL: uri, design: d };
      } catch (e) {
        failed.push(`${i.label}: ${e instanceof Error ? e.message : e}`);
      }
    }
    if (closed.current) return;
    if (Object.keys(made).length) onDone(made);
    if (!failed.length) return onClose();
    setOn(Object.fromEntries(items.map((i) => [i.id, !!on[i.id] && !made[i.id]])));
    setErr(`Not made: ${failed.join(" ")}${Object.keys(made).length ? " The others are in the profile now." : ""}`);
    setBusy(false);
  };
  const count = items.filter((i) => on[i.id]).length;

  return (
    <div className="modal" role="dialog" aria-modal="true" aria-label={"Make the missing badges for " + title} onClick={(e) => e.target === e.currentTarget && close()}>
      <div className="maker">
        <div className="mk-head">
          <div className="grow">
            <h2>Make the missing badges</h2>
            <p className="muted small">
              For <b>{title}</b>{packName ? <> in <b>{packName}</b></> : null}. One way for every badge you pick, like the <a href="https://farizmohd70.github.io/FR-Badges/make.html?tab=style" target="_blank" rel="noopener">FR Badges style packs</a>. Each one can be changed afterwards with Edit.
            </p>
          </div>
          <button className="btn ghost sm" onClick={close} aria-label="Close">Close</button>
        </div>

        <label className="mk-how">
          <span className="mk-l">Make them with</span>
          {/* Nothing changes while the badges are being made: they use what was set when Make was pressed. */}
          <select className="field" value={how} disabled={busy} onChange={(e) => setHow(e.target.value)}>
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
                <label className="mk-check"><input type="checkbox" checked={!!on[i.id]} disabled={busy} onChange={(e) => setOn({ ...on, [i.id]: e.target.checked })} /> <b>{i.label}</b></label>
                <Preview d={d} />
                <div className="mk-itemwords">
                  {joined ? (
                    <span className="muted small">{i.parts!.map((p) => p.name).join(" + ")}, joined</span>
                  ) : (
                    <>
                      <input className="field" value={words[i.id].main} maxLength={40} disabled={busy} aria-label={i.label + " text"} onChange={(e) => setWords({ ...words, [i.id]: { ...words[i.id], main: e.target.value } })} />
                      <input className="field" value={words[i.id].sub} maxLength={40} placeholder="Second text" disabled={busy} aria-label={i.label + " second text"} onChange={(e) => setWords({ ...words, [i.id]: { ...words[i.id], sub: e.target.value } })} />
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
          <button className="btn" onClick={close}>Cancel</button>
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
