import { useEffect, useMemo, useRef, useState } from "react";
import "./fonts";
import { DEFAULT, FONTS, H, PRESETS, readDesign, withPreset, type Design, type Grad } from "./draw";
import { PLAIN, WHOLE, adjustPicture, joinSource, loadPicture, paint, pictureFile, ready, renderDesign } from "./library";
import { PackStyle, type Part } from "./PackStyle";
import { Pictures, type Place } from "./Pictures";
import { packLook, templateById, templateFor } from "./templates";

/** Made is a finished badge: its PNG (as a data: URI) and its design. */
export type Made = { name: string; imageURL: string; design: Design };

type Tab = "pack" | "looks" | "text" | "picture" | "colours" | "shape";
const TABS: [Tab, string][] = [["pack", "Pack style"], ["looks", "Looks"], ["text", "Text"], ["picture", "Picture"], ["colours", "Colours"], ["shape", "Shape"]];
const GRADS: [Grad, string][] = [["none", "None (one colour)"], ["h", "Left to right"], ["v", "Top to bottom"], ["d", "Diagonal"]];
const QUICK = ["#ffffff", "#000000", "#14161b", "#e6e9f0", "#ffd500", "#ff7300", "#e64141", "#ff4fd8", "#7f00ff", "#2563eb", "#00c6ff", "#2eb853", "#39ff88", "#c58f1d"];
const MAX_DATA = 2 << 20;
// The sliders' names for screen readers (the row titles are plain text).
const RANGE_LABELS: Partial<Record<keyof Design, string>> = {
  s2: "Second line size", sz: "Text size", ls: "Letter spacing", tow: "Outline width", shs: "Shadow strength", gw: "Glow size",
  imz: "Picture size", pbr: "Picture brightness", bgo: "Background opacity", bw: "Border width", rd: "Corner roundness",
  px: "Space left and right", mg: "Outside margin",
};

/** MakeBadge is the badge maker (after FR Badges' maker): looks, text, a
 * picture (a pack's badge, a logo, an icon, a flag or your own image),
 * colours and shape, drawn live. */
export function MakeBadge({ label, text, design, neon, current, parts, packUrl, packName, onDone, onClose }: {
  label: string; // the Silo value, such as "DV HLG"
  text: string; // the text to start with, such as "DV+HLG"
  design?: unknown; // the design of the badge being edited
  neon?: boolean; // the pack draws text without a plate
  current?: { name: string; imageURL: string }; // the pack's badge on this value now
  parts?: Part[]; // the pack's badges a combined value is made of, such as DV and HLG
  packUrl?: string; // the profile's pack
  packName?: string;
  onDone: (m: Made) => void;
  onClose: () => void;
}) {
  const start = useMemo(() => {
    const old = readDesign(design);
    if (old) return old;
    return firstDesign({ text, neon, current, parts, packUrl, packName });
  }, [design, text, neon, current, parts, packUrl, packName]);
  const [d, setD] = useState<Design>(start);
  // Undo steps: the design and the uploaded picture it had.
  const [past, setPast] = useState<{ d: Design; upload: HTMLCanvasElement | null }[]>([]);
  // A new badge opens on Pack style only when the pack has something there.
  const packHas = (parts && parts.length > 1) || !!templateFor(packUrl, packName) || !!packLook(packName);
  const [tab, setTab] = useState<Tab>(design ? (start.tpl || start.pic.startsWith("join:") ? "pack" : start.pic ? "picture" : "looks") : current ? "picture" : packHas ? "pack" : "looks");
  // The picture: one from an address (kept in the design) or your own upload.
  const [upload, setUpload] = useState<HTMLCanvasElement | null>(null);
  const [remote, setRemote] = useState<{ src: string; cv: HTMLCanvasElement } | null>(null);
  const [failed, setFailed] = useState("");
  const [name, setName] = useState(text);
  const [bg, setBg] = useState<"dark" | "light" | "check">("dark");
  const [width, setWidth] = useState(0);
  const [err, setErr] = useState("");
  const [swatchFor, setSwatchFor] = useState<"bg1" | "bg2" | "fg" | "bc">("bg1");
  const canvas = useRef<HTMLCanvasElement>(null);
  const thumbs = useRef<(HTMLCanvasElement | null)[]>([]);
  // Counts picture choices, so an upload still being read when another
  // picture is chosen is dropped.
  const picks = useRef(0);
  // False once the maker is closed: a finished export then changes nothing.
  const open = useRef(true);
  useEffect(() => {
    open.current = true;
    return () => {
      open.current = false;
    };
  }, []);

  const set = (patch: Partial<Design>) => {
    if ("pic" in patch && patch.pic !== d.pic) {
      picks.current++;
      // Another picture replaces your upload for good: clearing that picture
      // later (a template, a look) must not bring the upload back. Undo does.
      if (patch.pic) setUpload(null);
    }
    setPast((p) => [...p.slice(-49), { d, upload }]);
    setD((cur) => ({ ...cur, ...patch }));
  };
  const undo = () => {
    if (!past.length) return;
    const last = past[past.length - 1];
    picks.current++;
    setD(last.d);
    setUpload(last.upload);
    setPast((p) => p.slice(0, -1));
  };

  useEffect(() => {
    if (!d.pic) return;
    let live = true;
    const { pic, pnm } = d;
    setFailed("");
    loadPicture(pic)
      .then((cv) => live && setRemote({ src: pic, cv }))
      .catch((e) => {
        if (!live) return;
        setFailed(pic);
        setErr(`${pnm || "The picture"}: ${e instanceof Error ? e.message : e}`);
      });
    return () => {
      live = false;
    };
  }, [d.pic]); // only a new address loads a picture
  const base = d.pic ? (remote?.src === d.pic ? remote.cv : null) : upload;
  const loading = !!d.pic && !base && failed !== d.pic;
  const img = useMemo(() => (base ? adjustPicture(base, d) : null), [base, d.psh, d.ptn, d.ptc, d.pbr]);

  // Draw the badge, and the looks with this badge's text.
  useEffect(() => {
    let live = true;
    void ready(d).then(() => {
      if (!live || !canvas.current) return;
      setWidth(paint(canvas.current, d, img));
      if (tab === "looks")
        PRESETS.forEach((p, i) => {
          const cv = thumbs.current[i];
          if (cv) paint(cv, withPreset(d, p), img);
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
    const mine = ++picks.current;
    try {
      const cv = await pictureFile(file);
      if (mine !== picks.current) return; // another picture was chosen meanwhile
      setUpload(cv);
      pick({ pic: "", pnm: file.name }, d.txt.trim() || d.t2.trim() ? "beside" : "whole");
    } catch (e) {
      if (mine === picks.current) setErr(e instanceof Error ? e.message : String(e));
    }
  };
  /** pick puts a picture on the badge: a pack's badge as the whole badge, a logo or flag beside the text. */
  const pick = (p: Partial<Design>, place: Place) => {
    if (place === "whole") set({ ...PLAIN, ...WHOLE, ...p });
    else set({ ...PLAIN, imz: d.txt.trim() || d.t2.trim() ? 56 : 100, ...p });
  };
  const removePicture = () => {
    picks.current++;
    setUpload(null);
    set({ pic: "", pnm: "", ...(d.txt.trim() || d.t2.trim() ? {} : { txt: text, px: 72 }) });
  };

  /** render draws the finished badge on a fresh canvas. */
  const render = () => renderDesign(d, upload);
  const use = async () => {
    if (loading || (d.pic && !base)) return setErr("Wait for the picture, or remove it on the Picture tab.");
    const uri = (await render()).toDataURL("image/png");
    if (!open.current) return; // closed while it was drawing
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
      <input type="range" min={min} max={max} value={d[k] as number} aria-label={RANGE_LABELS[k] || String(k)} onChange={(e) => set({ [k]: +e.target.value } as Partial<Design>)} />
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
          {tab === "pack" && <PackStyle d={d} set={set} pick={pick} text={text} parts={parts} packUrl={packUrl} packName={packName} />}
          {d.tpl && tab !== "pack" && tab !== "looks" && (
            <p className="msg">Drawn with the {templateById(d.tpl)?.name || "pack"} template, which has its own colours and shape. Pick a look on the Looks tab to use your own instead.</p>
          )}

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
              {row("Text", <input className="field" value={d.txt} maxLength={40} aria-label="Text" onChange={(e) => set({ txt: e.target.value })} />)}
              {row("Second line", <input className="field" value={d.t2} maxLength={40} placeholder="Optional, goes under the text" aria-label="Second line" onChange={(e) => set({ t2: e.target.value })} />)}
              {d.t2.trim() && row("Second line size", range("s2", 40, 110, "%"))}
              {row("Symbol before", <input className="field mk-sym" value={d.sym} maxLength={3} placeholder="Optional" aria-label="Symbol before" onChange={(e) => set({ sym: e.target.value })} />)}
              {row("Font", (
                <select className="field" value={d.font} aria-label="Font" onChange={(e) => set({ font: e.target.value })}>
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

          {tab === "picture" && (
            <>
              {(base || loading || d.pic) && (
                <div className="mk-picbox">
                  {row("Picture", (
                    <div className="mk-inline">
                      <span className="mk-picname">{loading ? "Loading " : ""}{d.pnm || "Your own image"}</span>
                      <button className="btn ghost sm" onClick={removePicture}>Remove</button>
                    </div>
                  ))}
                  {row("Size", range("imz", 20, 100, "%"))}
                  {row("Shape", (
                    <div className="pills">{[[0, "As it is"], [1, "Rounded"], [2, "Circle"]].map(([v, l]) => (
                      <button key={v} className={"pill" + (d.psh === v ? " on" : "")} onClick={() => set({ psh: v as number })}>{l}</button>))}</div>
                  ))}
                  {row("Colour", <div className="mk-inline">{check("ptn", "One colour")}{!!d.ptn && colour("ptc", "Picture colour")}</div>, "Turns a logo white, black or any colour, like Badger's logo tint.")}
                  {row("Brightness", range("pbr", 30, 200, "%"))}
                  {row("Layout", (
                    <div className="pills">
                      <button className={"pill" + (!d.txt.trim() && !d.t2.trim() ? " on" : "")} onClick={() => set({ txt: "", t2: "", sym: "", px: 0, imz: 100 })}>Picture only</button>
                      <button className={"pill" + (d.txt.trim() || d.t2.trim() ? " on" : "")} onClick={() => set({ txt: d.txt.trim() ? d.txt : text, px: d.px || 72, imz: Math.min(d.imz, 56) })}>Picture and text</button>
                    </div>
                  ), "With text, the picture goes before it. The plate is on the Colours tab.")}
                </div>
              )}
              {!base && !loading && !d.pic && d.pnm && design != null && <p className="muted small">This badge had your own image: add it again with Upload. Designs keep the settings, not your own picture.</p>}
              <Pictures d={d} set={set} pick={pick} onUpload={pickImage} current={current} packUrl={packUrl} packName={packName} />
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

/** firstDesign is where a new badge starts: from the value's badge in the
 * pack, from the pack's own badges joined, with the pack's template or look,
 * or as text in a look that suits the pack. */
function firstDesign({ text, neon, current, parts, packUrl, packName }: {
  text: string; neon?: boolean; current?: { name: string; imageURL: string }; parts?: Part[]; packUrl?: string; packName?: string;
}): Design {
  if (current) return { ...DEFAULT, ...WHOLE, pic: current.imageURL, pnm: current.name } as Design;
  if (parts && parts.length > 1) return { ...DEFAULT, ...WHOLE, pic: joinSource(parts.map((p) => p.url)), pnm: parts.map((p) => p.name).join(" + ") } as Design;
  const t = templateFor(packUrl, packName);
  if (t) return { ...DEFAULT, tpl: t.id, txt: text };
  const look = packLook(packName) || (neon ? "Neon text" : "Glass");
  return withPreset({ ...DEFAULT, txt: text }, PRESETS.find((p) => p.n === look)!);
}
