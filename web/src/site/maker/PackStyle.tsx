import { useEffect, useRef } from "react";
import { PRESETS, withPreset, type Design } from "./draw";
import { LOGOS, PLAIN, WHOLE, joinParts, joinSource, renderDesign } from "./library";
import { TEMPLATES, packLook, templateFor } from "./templates";
import type { Pick } from "./Pictures";

/** A pack badge a combined value can be joined from: "DV" and "HLG" for "DV HLG". */
export type Part = { name: string; url: string };

/** Thumb draws a design into a small canvas. */
function Thumb({ d }: { d: Design }) {
  const ref = useRef<HTMLCanvasElement>(null);
  const key = JSON.stringify(d);
  useEffect(() => {
    let live = true;
    renderDesign(d)
      .then((cv) => {
        const el = ref.current;
        if (!live || !el) return;
        el.width = cv.width;
        el.height = cv.height;
        el.getContext("2d")!.drawImage(cv, 0, 0);
      })
      .catch(() => undefined);
    return () => {
      live = false;
    };
  }, [key]); // the design's contents, not its identity
  return <canvas ref={ref} />;
}

/** The maker's "Pack style" tab: make the badge in the look of the profile's
 * pack, by joining the pack's own badges, with the creator's template, or
 * with the pack's look. */
export function PackStyle({ d, set, pick, text, parts, packUrl, packName }: {
  d: Design;
  set: (p: Partial<Design>) => void;
  pick: Pick;
  text: string;
  parts?: Part[];
  packUrl?: string;
  packName?: string;
}) {
  const mine = templateFor(packUrl, packName);
  const look = packLook(packName);
  const words = d.txt.trim() ? d.txt : text;
  const join = joinParts(d.pic);
  const gap = join?.gap ?? 8;
  const joinDesign = (g: number): Partial<Design> => ({ pic: joinSource(parts!.map((p) => p.url), g), pnm: parts!.map((p) => p.name).join(" + ") });
  const tplDesign = (id: string): Design => ({ ...d, tpl: id, pic: d.pic.startsWith("flag:") ? d.pic : "", pnm: d.pic.startsWith("flag:") ? d.pnm : "", txt: words, sym: "", ic: "" });
  // A look keeps a flag or logo, not a pack badge or joined badges.
  const keep = d.pic.startsWith("flag:") || LOGOS.some((l) => l.url === d.pic);
  const lookDesign = (n: string) =>
    withPreset({ ...d, txt: words, pic: keep ? d.pic : "", pnm: keep ? d.pnm : "", px: d.px || 72, imz: Math.min(d.imz, 56) }, PRESETS.find((p) => p.n === n)!);
  const templates = [...TEMPLATES].sort((a, b) => +(b === mine) - +(a === mine));

  return (
    <div className="mk-pack">
      {parts && parts.length > 1 && (
        <section>
          <h3>Join this pack's badges</h3>
          <p className="muted small">Puts the pack's own {parts.map((p) => p.name).join(" and ")} badges side by side, so it matches the rest exactly.</p>
          <button className={"mk-option" + (join ? " on" : "")} onClick={() => pick(joinDesign(gap), "whole")}>
            <Thumb d={{ ...d, ...PLAIN, ...WHOLE, ...joinDesign(gap) }} />
            <span>{join ? "In use" : "Use the joined badges"}</span>
          </button>
          {join && (
            <label className="mk-gap">
              <span className="muted small">Gap</span>
              <input type="range" min={0} max={30} value={gap} onChange={(e) => set(joinDesign(+e.target.value))} />
              <output>{gap}%</output>
            </label>
          )}
        </section>
      )}

      <section>
        <h3>Creator templates</h3>
        <p className="muted small">
          The creator's own way of drawing their badges, with your words. {mine ? <>This pack was drawn with <b>{mine.name}</b>.</> : "This pack's creator has no template here; the ones below still work."}
        </p>
        <div className="mk-options">
          {templates.map((t) => (
            <button key={t.id} className={"mk-option" + (d.tpl === t.id ? " on" : "")} onClick={() => set(tplDesign(t.id))} title={`${t.name} by ${t.by}`}>
              <Thumb d={tplDesign(t.id)} />
              <span>{t.by} · {t.name}{t === mine ? " (this pack)" : ""}</span>
            </button>
          ))}
        </div>
        {d.tpl && (
          <div className="mk-tplwords">
            <label><span>Text</span><input className="field" value={d.txt} maxLength={40} onChange={(e) => set({ txt: e.target.value })} /></label>
            <label><span>Second text</span><input className="field" value={d.t2} maxLength={40} placeholder="Optional, like HDR or 10-BIT" onChange={(e) => set({ t2: e.target.value })} /></label>
          </div>
        )}
        <p className="muted small">Templates from <a href="https://github.com/jayedanik/nuvio-master-badge-system" target="_blank" rel="noopener">Master System</a> (MIT), with open fonts in place of its Windows ones.</p>
      </section>

      {look && (
        <section>
          <h3>This pack's look</h3>
          <p className="muted small">{packName} was drawn with the FR Badges maker's <b>{look}</b> look, which this maker has too.</p>
          <button className="btn sm" onClick={() => set(lookDesign(look))}>Use the {look} look</button>
        </section>
      )}
    </div>
  );
}
