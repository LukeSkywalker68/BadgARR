import type { Assignment, Look, SiloStyle } from "./types";
import { STANDARD, artURL, fallback } from "./art";

function Chips<T extends string>({ value, options, onChange, disabled }: {
  value: T | undefined; options: [T, string][]; onChange: (v: T) => void; disabled?: boolean;
}) {
  return (
    <div className="pills">
      {options.map(([v, label]) => (
        <button key={v} type="button" className={"pill" + (value === v ? " on" : "")} disabled={disabled} onClick={() => onChange(v)}>{label}</button>
      ))}
    </div>
  );
}

/** BadgeLookPanel: every badge one size (FR Glass), and the plate drawn
 * behind logos that come without one. */
export function BadgeLookPanel({ look, onChange, sample }: { look: Look | null; onChange: (l: Look | null) => void; sample: Assignment[] }) {
  const on = !!look?.standard;
  const l = look || STANDARD;
  const set = (patch: Partial<Look>) => onChange({ ...l, standard: true, ...patch });
  return (
    <section className="panel">
      <div className="phd">
        <h2>Badge look</h2>
        <label className="toggle"><input type="checkbox" checked={on} onChange={(e) => onChange(e.target.checked ? { ...STANDARD, ...look, standard: true } : null)} /> Same size for every badge</label>
      </div>
      <p className="muted small" style={{ margin: "0 0 12px" }}>
        Badges from different creators come in different sizes. With this on, BadgARR draws every badge at the size of the FR Glass pack, and puts logos that have no
        plate of their own on one.{!on && " Off: Silo gets the images as the pack has them."}
      </p>
      <div className={"lookrows" + (on ? "" : " off")}>
        <div className="lookrow"><span>Plate</span>
          <Chips disabled={!on} value={l.plate || "pack"} onChange={(v) => set({ plate: v })}
            options={[["pack", "Pack colours"], ["glass", "Glass"], ["black", "Black"], ["white", "White"], ["none", "None"]]} />
        </div>
        <div className="lookrow"><span>Border</span>
          <Chips disabled={!on} value={l.border || "pack"} onChange={(v) => set({ border: v })}
            options={[["pack", "Pack"], ["none", "None"], ["subtle", "Subtle"], ["strong", "Strong"]]} />
        </div>
        <div className="lookrow"><span>Shape</span>
          <Chips disabled={!on} value={l.shape || "rounded"} onChange={(v) => set({ shape: v })}
            options={[["rounded", "Rounded"], ["pill", "Pill"], ["square", "Square"]]} />
        </div>
      </div>
      {sample.length > 0 && (
        <div className="lookstrip">
          {sample.map((a) => {
            const raw = a.imageData || a.imageURL;
            return <img key={a.target} className="bimg" src={a.imageData ? raw : artURL(a.imageURL, a.plate, look)} onError={fallback(raw)} alt={a.name} title={a.name} />;
          })}
        </div>
      )}
    </section>
  );
}

const FILLS: [string, string][] = [["default", "Style default"], ["#2A2A2AB3", "Dark"], ["#334155B3", "Slate"], ["#000000FF", "Black"], ["#FFFFFFFF", "White"], ["#00000000", "None"]];
const TEXTS: [string, string][] = [["default", "Style default"], ["#FFFFFFFF", "White"], ["#000000FF", "Black"], ["#F5C518FF", "Yellow"], ["#CBD5E1FF", "Silver"]];

function Swatches({ value, options, onChange, disabled }: { value?: string; options: [string, string][]; onChange: (v: string) => void; disabled?: boolean }) {
  return (
    <div className="pills">
      {options.map(([v, label]) =>
        v === "default" ? (
          <button key={v} type="button" className={"pill" + ((value || "default") === v ? " on" : "")} disabled={disabled} onClick={() => onChange(v)}>{label}</button>
        ) : (
          <button key={v} type="button" className={"swatch" + (value === v ? " on" : "") + (v.endsWith("00") && v.length === 9 ? " clear" : "")} disabled={disabled}
            onClick={() => onChange(v)} title={label} aria-label={label} style={{ background: "#" + v.slice(1, 7) + v.slice(7) }} />
        ),
      )}
    </div>
  );
}

/** SiloStylePanel: the look of Silo's own text badges, as Admin › Server ›
 * Appearance › Poster badges sets it. */
export function SiloStylePanel({ style, onChange }: { style: SiloStyle | null; onChange: (s: SiloStyle | null) => void }) {
  const on = !!style;
  const s = style || {};
  const set = (patch: SiloStyle) => onChange({ ...s, ...patch });
  const row = (label: string, el: React.ReactNode) => <div className="lookrow"><span>{label}</span>{el}</div>;
  return (
    <section className="panel">
      <div className="phd">
        <h2>Silo's text badges</h2>
        <label className="toggle"><input type="checkbox" checked={on} onChange={(e) => onChange(e.target.checked ? { preset: "classic" } : null)} /> Set their style</label>
      </div>
      <p className="muted small" style={{ margin: "0 0 12px" }}>
        The badges Silo draws as text (values with no image), with Silo's own options.{!on && " Off: Silo keeps its style."}
      </p>
      <div className={"lookrows" + (on ? "" : " off")}>
        {row("Look", <Chips disabled={!on} value={s.preset} onChange={(v) => set({ preset: v })}
          options={[["minimal", "Minimal"], ["classic", "Classic"], ["vibrant", "Vibrant"], ["pill", "Pill"], ["square", "Square"], ["plate", "Plate"], ["band", "Band"]]} />)}
        {row("Shape", <Chips disabled={!on} value={s.shape || "default"} onChange={(v) => set({ shape: v })}
          options={[["default", "Style default"], ["pill", "Pill"], ["rounded", "Rounded"], ["square", "Square"]]} />)}
        {row("Weight", <Chips disabled={!on} value={s.weight || "default"} onChange={(v) => set({ weight: v })}
          options={[["default", "Style default"], ["regular", "Regular"], ["semibold", "Semibold"], ["extrabold", "Extra bold"]]} />)}
        {row("Letters", <Chips disabled={!on} value={s.letters || "default"} onChange={(v) => set({ letters: v })}
          options={[["default", "Style default"], ["capitals", "Capitals"], ["written", "As written"]]} />)}
        {row("Shadow", <Chips disabled={!on} value={s.shadow || "default"} onChange={(v) => set({ shadow: v })}
          options={[["default", "Style default"], ["on", "Shadow"], ["off", "No shadow"]]} />)}
        {row("Fill", <Swatches disabled={!on} value={s.fill} options={FILLS} onChange={(v) => set({ fill: v })} />)}
        {row("Text", <Swatches disabled={!on} value={s.text} options={TEXTS} onChange={(v) => set({ text: v })} />)}
        {row("Border", <Chips disabled={!on} value={s.border || "default"} onChange={(v) => set({ border: v })}
          options={[["default", "Style default"], ["none", "None"], ["subtle", "Subtle"], ["strong", "Strong"]]} />)}
      </div>
    </section>
  );
}
