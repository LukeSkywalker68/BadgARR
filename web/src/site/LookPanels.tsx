import type { Assignment, Look } from "./types";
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
