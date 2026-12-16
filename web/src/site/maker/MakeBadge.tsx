import { useEffect, useMemo, useRef, useState } from "react";
import "./fonts";
import { DEFAULT, FONTS, H, ICONS, PRESETS, draw, fontsReady, readDesign, withPreset, type Design, type Grad } from "./draw";

/** Made is a finished badge: its PNG (as a data: URI) and its design. */
export type Made = { name: string; imageURL: string; design: Design };

type Img = HTMLImageElement | null;
type Tab = "looks" | "text" | "icon" | "colours" | "shape";
const TABS: [Tab, string][] = [["looks", "Looks"], ["text", "Text"], ["icon", "Icon"], ["colours", "Colours"], ["shape", "Shape"]];
const GRADS: [Grad, string][] = [["none", "None (one colour)"], ["h", "Left to right"], ["v", "Top to bottom"], ["d", "Diagonal"]];
const QUICK = ["#ffffff", "#000000", "#14161b", "#e6e9f0", "#ffd500", "#ff7300", "#e64141", "#ff4fd8", "#7f00ff", "#2563eb", "#00c6ff", "#2eb853", "#39ff88", "#c58f1d"];
const MAX_DATA = 2 << 20;

/** MakeBadge is the badge maker (after FR Badges' maker): looks, text, icon,
 * colours and shape, drawn live. */
export function MakeBadge({ label, text, design, neon, onDone, onClose }: {
  label: string; // the Silo value, such as "DV HLG"
  text: string; // the text to start with, such as "DV+HLG"
  design?: unknown; // the design of the badge being edited
  neon?: boolean; // the pack draws text without a plate
  onDone: (m: Made) => void;
  onClose: () => void;
}) {
  const start = useMemo(() => {
    const old = readDesign(design);
    if (old) return old;
    return withPreset({ ...DEFAULT, txt: text }, PRESETS.find((p) => p.n === (neon ? "Neon text" : "Glass"))!);
  }, [design, text, neon]);
  const [d, setD] = useState<Design>(start);
  const [past, setPast] = useState<Design[]>([]);
  const [tab, setTab] = useState<Tab>("looks");
  const [img, setImg] = useState<Img>(null);
  const [name, setName] = useState(text);
  const [bg, setBg] = useState<"dark" | "light" | "check">("dark");
  const [width, setWidth] = useState(0);
  const [err, setErr] = useState("");
  const [swatchFor, setSwatchFor] = useState<"bg1" | "bg2" | "fg" | "bc">("bg1");
  const canvas = useRef<HTMLCanvasElement>(null);
  const thumbs = useRef<(HTMLCanvasElement | null)[]>([]);

  const set = (patch: Partial<Design>) => {
    setPast((p) => [...p.slice(-49), d]);
    setD((cur) => ({ ...cur, ...patch }));
  };
  const undo = () => {
    if (!past.length) return;
    setD(past[past.length - 1]);
    setPast((p) => p.slice(0, -1));
  };

  // Draw the badge, and the looks with this badge's text.
  useEffect(() => {
    let live = true;
    fontsReady(d).then(() => {
      if (!live || !canvas.current) return;
      setWidth(draw(canvas.current, d, img));
      if (tab === "looks")
        PRESETS.forEach((p, i) => {
          const cv = thumbs.current[i];
          if (cv) draw(cv, withPreset(d, p), img);
        });
    });
    return () => {
      live = false;
    };
  }, [d, img, tab]);

  useEffect(() => {
    const key = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    document.addEventListener("keydown", key);
    return () => document.removeEventListener("keydown", key);
  }, [onClose]);

  const pickImage = async (file: File | undefined) => {
    if (!file) return;
    setErr("");
    if (!/^image\/(png|jpeg|webp|svg\+xml)$/.test(file.type)) return setErr("Use a PNG, JPG, WebP or SVG image.");
    const url = URL.createObjectURL(file);
    const el = new Image();
    el.src = url;
    try {
      await el.decode();
      setImg(el);
    } catch {
      setErr("This image could not be read.");
    }
  };

  /** render draws the finished badge on a fresh canvas. */
  const render = async () => {
    await fontsReady(d);
    const cv = document.createElement("canvas");
    draw(cv, d, img);
    return cv;
  };
  const use = async () => {
    const uri = (await render()).toDataURL("image/png");
    if (uri.length > MAX_DATA) return setErr("This badge is too large (over 2 MB). Use a smaller image.");
    onDone({ name: name.trim() || label, imageURL: uri, design: d });
  };
  const download = async () => {
    const cv = await render();
    cv.toBlob((blob) => {
      if (!blob) return;
      const a = document.createElement("a");
      a.href = URL.createObjectURL(blob);
      a.download = (name.trim() || "badge").replace(/[^\w.+-]+/g, "-") + ".png";
      a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 2000);
    }, "image/png");
  };

  const range = (k: keyof Design, min: number, max: number, unit = "") => (
    <span className="mk-range">
      <input type="range" min={min} max={max} value={d[k] as number} onChange={(e) => set({ [k]: +e.target.value } as Partial<Design>)} />
      <output>{d[k] as number}{unit}</output>
    </span>
  );
  const colour = (k: keyof Design, title: string) => (
    <input type="color" className="mk-color" value={d[k] as string} title={title} aria-label={title} onChange={(e) => set({ [k]: e.target.value } as Partial<Design>)} />
  );
  const check = (k: keyof Design, text: string) => (
    <label className="mk-check"><input type="checkbox" checked={!!d[k]} onChange={(e) => set({ [k]: e.target.checked ? 1 : 0 } as Partial<Design>)} /> {text}</label>
  );
  const row = (title: string, el: React.ReactNode, hint?: string) => (
    <div className="mk-row"><span className="mk-l">{title}</span><div className="mk-c">{el}{hint && <small>{hint}</small>}</div></div>
  );

  return (
    <div className="modal" role="dialog" aria-modal="true" aria-label={"Make a badge for " + label} onClick={(e) => e.target === e.currentTarget && onClose()}>
      <div className="maker">
        <div className="mk-head">
          <div className="grow">
            <h2>Make a badge</h2>
            <p className="muted small">For <b>{label}</b>. Based on the <a href="https://farizmohd70.github.io/FR-Badges/make.html?tab=badge" target="_blank" rel="noopener">FR Badges maker</a>.</p>
          </div>
          <button className="btn ghost sm" onClick={undo} disabled={!past.length}>Undo</button>
          <button className="btn ghost sm" onClick={onClose} aria-label="Close">Close</button>
        </div>

        <div className={"mk-stage " + bg}>
          <canvas ref={canvas} className="mk-canvas" />
        </div>
        <div className="mk-under">
          <div className="seg" role="group" aria-label="Background">
            {([["dark", "Dark"], ["light", "Light"], ["check", "See-through"]] as const).map(([k, l]) => (
              <button key={k} className={bg === k ? "on" : ""} onClick={() => setBg(k)}>{l}</button>
            ))}
          </div>
          <span className="muted small">{width} × {H} px · Silo gets it at the same size as your other badges.</span>
        </div>

        <div className="seg mk-tabs" role="tablist">
          {TABS.map(([k, l]) => (
            <button key={k} role="tab" aria-selected={tab === k} className={tab === k ? "on" : ""} onClick={() => setTab(k)}>{l}</button>
          ))}
        </div>

        <div className="mk-body">
          {tab === "looks" && (
            <div className="mk-looks">
              {PRESETS.map((p, i) => (
                <button key={p.n} className="mk-look" onClick={() => set(withPreset(d, p))} title={p.n}>
                  <canvas ref={(el) => { thumbs.current[i] = el; }} />
                  <span>{p.n}</span>
                </button>
              ))}
            </div>
          )}

          {tab === "text" && (
            <>
              {row("Text", <input className="field" value={d.txt} maxLength={40} onChange={(e) => set({ txt: e.target.value })} />)}
              {row("Second line", <input className="field" value={d.t2} maxLength={40} placeholder="Optional, goes under the text" onChange={(e) => set({ t2: e.target.value })} />)}
              {d.t2.trim() && row("Second line size", range("s2", 40, 110, "%"))}
              {row("Symbol before", <input className="field mk-sym" value={d.sym} maxLength={3} placeholder="Optional" onChange={(e) => set({ sym: e.target.value })} />)}
              {row("Font", (
                <select className="field" value={d.font} onChange={(e) => set({ font: e.target.value })}>
                  {FONTS.map((f) => <option key={f} value={f}>{f}</option>)}
                </select>
              ))}
              {row("Weight", (
                <div className="pills">{[[400, "Regular"], [700, "Bold"], [800, "Extra bold"]].map(([v, l]) => (
                  <button key={v} className={"pill" + (d.wt === v ? " on" : "")} onClick={() => set({ wt: v as number })}>{l}</button>))}</div>
              ))}
              {row("Size", range("sz", 60, 170))}
              {row("Letter spacing", range("ls", 0, 20))}
              {row("Case", (
                <div className="pills">{([["n", "As typed"], ["u", "UPPERCASE"]] as const).map(([v, l]) => (
                  <button key={v} className={"pill" + (d.cs === v ? " on" : "")} onClick={() => set({ cs: v })}>{l}</button>))}</div>
              ))}
              {row("Text colour", (
                <div className="mk-inline">
                  {colour("fg", "Text colour")}
                  <select className="field" value={d.tgd} onChange={(e) => set({ tgd: e.target.value as Grad })} aria-label="Text gradient">
                    {GRADS.map(([v, l]) => <option key={v} value={v}>{v === "none" ? "One colour" : "Gradient: " + l.toLowerCase()}</option>)}
                  </select>
                  {d.tgd !== "none" && colour("fg2", "Text gradient end colour")}
                </div>
              ), "A gradient gives lettering like the FR Neon pack.")}
              {row("Outline", <div className="mk-inline">{range("tow", 0, 14)}{d.tow > 0 && colour("toc", "Outline colour")}</div>)}
              {row("Shadow", <div className="mk-inline">{check("sh", "Soft shadow behind the text")}{!!d.sh && range("shs", 10, 90)}</div>)}
              {row("Glow", <div className="mk-inline">{range("gw", 0, 60)}{d.gw > 0 && colour("gc", "Glow colour")}</div>)}
            </>
          )}

          {tab === "icon" && (
            <>
              <p className="muted small">Add a small picture before the text. Both are optional.</p>
              {row("Built-in icon", (
                <div className="mk-icons">
                  <button className={"pill" + (!d.ic ? " on" : "")} onClick={() => set({ ic: "" })}>None</button>
                  {ICONS.map(([k, l]) => (
                    <button key={k} className={"pill" + (d.ic === k ? " on" : "")} onClick={() => set({ ic: k })}>{l}</button>
                  ))}
                </div>
              ))}
              {row("Your own image", (
                <div className="mk-inline">
                  <input type="file" accept="image/png,image/jpeg,image/webp,image/svg+xml" onChange={(e) => pickImage(e.target.files?.[0])} />
                  {img && <button className="btn ghost sm" onClick={() => setImg(null)}>Remove image</button>}
                </div>
              ), "PNG, JPG, WebP or SVG. Only use images you have the right to use. A badge made from only an image works too: leave the text empty.")}
              {img && row("Image size", range("imz", 30, 90, "%"))}
              {!img && design != null && <p className="muted small">If this badge had your own image, add it again: designs keep the settings, not the picture.</p>}
            </>
          )}

          {tab === "colours" && (
            <>
              {row("Background", check("tr", "See-through background (text only)"))}
              {!d.tr && (
                <>
                  {row("Colour", (
                    <div className="mk-inline">
                      {colour("bg1", "Colour")}
                      <select className="field" value={d.gd} onChange={(e) => set({ gd: e.target.value as Grad })} aria-label="Gradient">
                        {GRADS.map(([v, l]) => <option key={v} value={v}>{v === "none" ? l : "Gradient: " + l.toLowerCase()}</option>)}
                      </select>
                      {d.gd !== "none" && colour("bg2", "Second colour")}
                    </div>
                  ))}
                  {row("Opacity", range("bgo", 0, 100, "%"))}
                  {row("Shine", check("gl", "Glossy shine on the top half"))}
                </>
              )}
              {row("Border", <div className="mk-inline">{range("bw", 0, 14)}{d.bw > 0 && colour("bc", "Border colour")}</div>)}
              {d.bw > 0 && row("Gradient border", <div className="mk-inline">{check("bgr", "Fade to a second colour")}{!!d.bgr && colour("bc2", "Border end colour")}</div>)}
              {row("Quick colours", (
                <div className="mk-quick">
                  <select className="field" value={swatchFor} onChange={(e) => setSwatchFor(e.target.value as typeof swatchFor)} aria-label="Apply a tapped colour to">
                    <option value="bg1">Colour</option><option value="bg2">Second colour</option><option value="fg">Text colour</option><option value="bc">Border colour</option>
                  </select>
                  <div className="mk-swatches">
                    {QUICK.map((c) => <button key={c} style={{ background: c }} title={c} aria-label={c} onClick={() => set({ [swatchFor]: c } as Partial<Design>)} />)}
                  </div>
                </div>
              ))}
            </>
          )}

          {tab === "shape" && (
            <>
              {row("Corner roundness", range("rd", 0, 120), "90 matches the usual badge corners; 120 is a full pill.")}
              {row("Space left and right", <div className="mk-inline">{range("px", 0, 160)}<button className="btn ghost sm" onClick={() => set({ px: 72 })}>Reset to 72</button></div>)}
              {row("Outside margin", range("mg", 0, 100), "Empty space on the left and right, so a glow, shadow or outline is not cut off.")}
            </>
          )}
        </div>

        {err && <div className="msg bad">{err}</div>}
        <div className="mk-foot">
          <label className="mk-name"><span>Badge name</span><input className="field" value={name} maxLength={60} onChange={(e) => setName(e.target.value)} /></label>
          <button className="btn" onClick={download}>Download PNG</button>
          <button className="btn primary" onClick={use}>Use this badge</button>
        </div>
      </div>
    </div>
  );
}
