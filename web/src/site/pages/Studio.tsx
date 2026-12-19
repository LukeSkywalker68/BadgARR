import { useMemo, useState } from "react";
import { errText } from "../../shared/api";
import { api, rememberNext, useApp, useLoad } from "../state";
import { profileBody, type Assignment, type Look, type MappingRow, type Pack, type Plate } from "../types";
import { STANDARD, artURL, fallback, plateOf, recolor } from "../art";
import { withPngs } from "../svg";
import { useApply } from "../apply";

// The Studio starts from the Kingsize Fusion Badges template
// (github.com/kingsizew/badges): the same 100 badges in seven styles, with
// colour tiers. Pick a style, recolour the tiers and the plate, and send it
// to Silo as a profile.

const REPO = "https://raw.githubusercontent.com/kingsizew/badges/main/";
const STYLES = [
  { id: "badge", label: "Default colored" },
  { id: "tinted_badges", label: "Tinted" },
  { id: "colored_outline_badges", label: "Colored outline" },
  { id: "solid_badges", label: "Solid" },
  { id: "white_badges", label: "White" },
  { id: "mono_white_badges", label: "Mono white" },
  { id: "black_badges", label: "Black" },
];
const TIERS = [
  { hex: "#FFD500", label: "Tier 1 · Gold" },
  { hex: "#176BE8", label: "Tier 2 · Blue" },
  { hex: "#2EB853", label: "Tier 3 · Green" },
  { hex: "#FF7300", label: "Tier 4 · Orange" },
  { hex: "#E64141", label: "Tier 5 · Red" },
  { hex: "#BBDEFB", label: "Special tags" },
];

// The Studio's choices stay while you move around the site.
const saved = { style: "badge", colors: Object.fromEntries(TIERS.map((t) => [t.hex, t.hex])) as Record<string, string>, shape: "rounded", border: "pack" };

export function Studio() {
  const { me, toast } = useApp();
  const { apply, element } = useApply();
  const [style, setStyle] = useState(saved.style);
  const [colors, setColors] = useState(saved.colors);
  const [shape, setShape] = useState(saved.shape);
  const [border, setBorder] = useState(saved.border);
  const [making, setMaking] = useState(false);
  const url = REPO + style + ".json";
  const { data: pack, error } = useLoad(() => api.get<Pack>("/api/pack?url=" + encodeURIComponent(url)), [url]);
  const swap = useMemo(() => Object.fromEntries(Object.entries(colors).filter(([from, to]) => from !== to)), [colors]);
  const look: Look = { ...STANDARD, border, shape };
  const styleLabel = STYLES.find((s) => s.id === style)!.label;
  const name = `Studio · Kingsize ${styleLabel}`;
  const keep = (patch: Partial<typeof saved>) => Object.assign(saved, patch);
  const plateFor = (p?: Plate): Plate | undefined => p && { ...p, fill: recolor(p.fill, swap), border: recolor(p.border, swap) };

  /** make maps the template and saves the recoloured result as a profile. */
  const make = async (progress: (t: string) => void) => {
    progress("Matching the badges to Silo's values…");
    const m = await api.post<{ rows: MappingRow[] }>("/api/mapping", { url });
    const assignments: Assignment[] = [];
    for (const row of m.rows) for (const target of row.targets || []) assignments.push({ target, name: row.name, imageURL: row.imageURL, plate: plateFor(row.plate) });
    if (!assignments.length) throw new Error("No badge in the template fits a Silo value.");
    const failed = await withPngs(assignments, progress);
    progress("Saving the profile…");
    const saved = await api.post<{ id: number }>("/api/profiles", profileBody(name, url, name,
      { assignments, enableBadges: true, replaceExisting: true, fillCombined: true, badgeSize: 0, manageRatings: false, ratings: [], look }));
    // Silo shows its own text badge for a value whose SVG could not be drawn.
    if (failed.length) toast(`Profile made. ${failed.length} SVG badge(s) could not be drawn; Silo shows its text badge for them.`);
    return saved.id;
  };
  const needSignIn = () => {
    if (me.user) return false;
    rememberNext(location.hash);
    location.hash = "#/signin";
    toast("Sign in to use the Studio.");
    return true;
  };
  const customize = async () => {
    if (needSignIn()) return;
    setMaking(true);
    try {
      location.hash = "#/profile/" + (await make(toast));
    } catch (e) {
      toast(errText(e));
      setMaking(false);
    }
  };

  return (
    <>
      <div className="phead">
        <div className="grow">
          <h1>Studio</h1>
          <p>
            Make your own badge set from the <a href="https://github.com/kingsizew/badges" target="_blank" rel="noopener">Kingsize Fusion Badges</a> template:
            pick a style, recolour it, and send it to Silo. Every badge is drawn at one size, like FR Glass.
          </p>
        </div>
      </div>
      <div className="layout">
        <div className="stackp">
          <section className="panel">
            <div className="phd"><h2>Style</h2><span className="sub">{pack ? `${pack.filters.length} badges` : ""}</span></div>
            <div className="pills">
              {STYLES.map((s) => (
                <button key={s.id} className={"pill" + (s.id === style ? " on" : "")} onClick={() => (keep({ style: s.id }), setStyle(s.id))}>{s.label}</button>
              ))}
            </div>
          </section>
          <section className="panel">
            <div className="phd"><h2>Preview</h2><span className="sub">As Silo will draw them</span></div>
            {error ? <div className="msg bad">{error.message}</div> : !pack ? <p className="muted">Loading the template…</p> : (
              (pack.groups?.length ? pack.groups : [{ id: "", name: "Badges" }]).map((g) => {
                const items = pack.filters.filter((f) => f.imageURL && (pack.groups?.length ? f.groupId === g.id : true));
                if (!items.length) return null;
                return (
                  <div className="group" key={g.id}>
                    <h3>{g.name} <i>{items.length}</i></h3>
                    <div className="studio-tiles">
                      {items.map((f) => (
                        <img key={f.id} className="bimg" loading="lazy" src={artURL(f.imageURL!, plateFor(plateOf(f)), look)} onError={fallback(f.imageURL!)} alt={f.name} title={f.name} />
                      ))}
                    </div>
                  </div>
                );
              })
            )}
          </section>
        </div>
        <aside className="sidecol">
          <section className="panel">
            <div className="phd"><h2>Colours</h2><button className="btn ghost sm" onClick={() => { const c = Object.fromEntries(TIERS.map((t) => [t.hex, t.hex])); keep({ colors: c }); setColors(c); }}>Reset</button></div>
            <div className="tiers">
              {TIERS.map((t) => (
                <label key={t.hex} className="tier">
                  <input type="color" value={colors[t.hex]} onChange={(e) => { const c = { ...colors, [t.hex]: e.target.value.toUpperCase() }; keep({ colors: c }); setColors(c); }} />
                  <span>{t.label}</span>
                  <code>{colors[t.hex]}</code>
                </label>
              ))}
            </div>
          </section>
          <section className="panel">
            <div className="phd"><h2>Plate</h2></div>
            <div className="lookrows">
              <div className="lookrow"><span>Shape</span>
                <div className="pills">{[["rounded", "Rounded"], ["pill", "Pill"], ["square", "Square"]].map(([v, l]) => (
                  <button key={v} className={"pill" + (shape === v ? " on" : "")} onClick={() => (keep({ shape: v }), setShape(v))}>{l}</button>))}</div>
              </div>
              <div className="lookrow"><span>Border</span>
                <div className="pills">{[["pack", "Style's"], ["none", "None"], ["subtle", "Subtle"], ["strong", "Strong"]].map(([v, l]) => (
                  <button key={v} className={"pill" + (border === v ? " on" : "")} onClick={() => (keep({ border: v }), setBorder(v))}>{l}</button>))}</div>
              </div>
            </div>
          </section>
          <section className="panel">
            <div className="phd"><h2>Use in Silo</h2></div>
            <p className="muted small" style={{ margin: "0 0 12px" }}>Saved as the profile “{name}”. Apply sends it to your Silo servers; they show it within a minute.</p>
            <div className="stack">
              <button className="btn primary" disabled={!pack} onClick={() => !needSignIn() && apply({ make, name })}>Apply</button>
              <button className="btn" disabled={!pack || making} onClick={customize}>{making ? "Making the profile…" : "Customize first"}</button>
            </div>
          </section>
        </aside>
      </div>
      {element}
    </>
  );
}
