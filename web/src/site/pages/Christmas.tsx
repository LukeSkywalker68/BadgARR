import type { RatingIcons, RatingIconsState } from "../types";

// The Christmas and New Year look of Silo's web player: a switch and its days.

const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];
const LENGTHS = [31, 29, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31];
const FROM = "12-01", TO = "01-06";

const two = (n: number) => String(n).padStart(2, "0");
const parts = (day: string) => day.split("-").map(Number) as [number, number];
const words = (day: string) => `${parts(day)[1]} ${MONTHS[parts(day)[0] - 1]}`;

/** inSeason says whether today is between two days of the year; from after to goes over New Year (as in webplayer/christmas.js). */
function inSeason(from: string, to: string, now = new Date()) {
  const day = `${two(now.getMonth() + 1)}-${two(now.getDate())}`;
  return from <= to ? day >= from && day <= to : day >= from || day <= to;
}

function Day({ label, value, onChange }: { label: string; value: string; onChange: (day: string) => void }) {
  const [month, day] = parts(value);
  const set = (m: number, d: number) => onChange(`${two(m)}-${two(Math.min(d, LENGTHS[m - 1]))}`);
  return (
    <div className="xmas-day" role="group" aria-label={label}>
      <span>{label}</span>
      <select className="field" value={day} aria-label={label + ": day"} onChange={(e) => set(month, +e.target.value)}>
        {Array.from({ length: LENGTHS[month - 1] }, (_, i) => <option key={i} value={i + 1}>{i + 1}</option>)}
      </select>
      <select className="field" value={month} aria-label={label + ": month"} onChange={(e) => set(+e.target.value, day)}>
        {MONTHS.map((m, i) => <option key={m} value={i + 1}>{m}</option>)}
      </select>
    </div>
  );
}

export function Christmas({ ri, state, change }: { ri: RatingIcons; state: RatingIconsState; change: (patch: Partial<RatingIcons>) => void }) {
  const from = ri.christmasFrom || FROM, to = ri.christmasTo || TO;
  const now = !!ri.christmas && inSeason(from, to);
  const tag = !ri.christmas ? "Off" : now ? "On now" : `From ${words(from)}`;
  return (
    <section className="panel">
      <div className="phd"><h2>Christmas and New Year</h2><span className={"tag" + (now ? " hl" : "")}>{tag}</span></div>
      <label className="toggle" style={{ marginBottom: 10 }}>
        <input type="checkbox" checked={!!ri.christmas} onChange={(e) => change({ christmas: e.target.checked })} /> Lights, snow and fireworks in Silo's web player
      </label>
      {ri.christmas && (
        <div className="xmas-days">
          <Day label="From" value={from} onChange={(christmasFrom) => change({ christmasFrom })} />
          <Day label="Until" value={to} onChange={(christmasTo) => change({ christmasTo })} />
        </div>
      )}
      <p className="muted small" style={{ margin: 0 }}>
        A string of lights, falling snow, a red and green glow and red buttons on every page of Silo in a browser, with snow and a Santa hat on a title's Play button, each year between these days
        {ri.christmas ? " (both included)" : ""}. On New Year's Eve and in January it turns to gold instead: a welcome screen with fireworks, shown once, then a golden garland, glow and buttons. It goes away while a video plays, and stands still for people who ask their device for less motion.
        Silo's phone, Mac and TV apps draw their own pages, so they don't show it.{" "}
        {state.proxy
          ? state.proxyMine
            ? "Everyone who opens Silo through BadgARR or has your add-on sees it."
            : "Through BadgARR's Silo address people see what an admin saved, not your choice here; your add-on shows yours."
          : "It shows with BadgARR's add-on, or for everyone once Silo is opened through BadgARR (Settings › Connections)."}
      </p>
    </section>
  );
}
