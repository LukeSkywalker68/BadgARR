import type { ReactElement } from "react";

// The Christmas and New Year look of Silo's web player on the preview's
// laptop, standing still: webplayer/christmas.js draws the real one. A change
// there belongs here too.

/** isNewYear says whether New Year's look takes the place of Christmas today (as in webplayer/christmas.js). */
export function isNewYear(now = new Date()) {
  return now.getMonth() === 0 || (now.getMonth() === 11 && now.getDate() === 31);
}

const COLORS = ["#ff4b41", "#3fa9f5", "#2ecc71", "#ff9f43", "#ffd93b"];

/** The same flakes each time, spread by a fixed row of numbers. */
const FLAKES = (() => {
  let seed = 7;
  const next = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
  return Array.from({ length: 88 }, () => {
    const near = next();
    return { x: next(), y: next(), r: 0.6 + near * near * 1.3, alpha: 0.3 + near * 0.45 };
  });
})();

/** Festive is the lights, the snow and the glow over a page of w by h pixels, from top down. */
export function Festive({ w, h, top }: { w: number; h: number; top: number }) {
  let wire = "M-20 3";
  const bulbs: ReactElement[] = [];
  for (let x = -20, n = 0; x < w; x += 100) {
    wire += ` Q${x + 50} 21 ${x + 100} 3`;
    for (const at of [0.22, 0.5, 0.78]) {
      const color = COLORS[(n * 3) % COLORS.length];
      bulbs.push(
        <g key={n} transform={`translate(${x + 100 * at} ${3 + 36 * at * (1 - at)}) rotate(${(0.5 - at) * 28})`}>
          <rect x="-1.7" y="-.4" width="3.4" height="3.6" rx=".9" fill="#26483b" />
          <g opacity={n % 3 ? 1 : 0.5}>
            <ellipse cy="8" rx="8" ry="9" fill={color} opacity=".22" />
            <path d="M0 14.2C-3.2 11.5-3 6-1.7 3.2H1.7C3 6 3.2 11.5 0 14.2z" fill={color} />
          </g>
        </g>,
      );
      n++;
    }
  }
  return (
    <svg className="scr-festive" style={{ top }} width={w} height={h - top} viewBox={`0 0 ${w} ${h - top}`} aria-hidden="true">
      {FLAKES.map((f, i) => <circle key={i} cx={f.x * w} cy={f.y * (h - top)} r={f.r} fill="#fff" opacity={f.alpha} />)}
      <path d={wire} fill="none" stroke="#2f6b52" strokeWidth="1.6" />
      {bulbs}
    </svg>
  );
}

/** Garland is New Year's golden cord with its sparks, and the glow, over a page of w by h pixels, from top down. */
export function Garland({ w, h, top }: { w: number; h: number; top: number }) {
  const parts = Array.from({ length: Math.ceil(w / 90) }, (_, n) => n * 90);
  const cord = "M0 0" + parts.map((x) => ` Q${x + 45} 15 ${x + 90} 0`).join("");
  return (
    <svg className="scr-festive gold" style={{ top }} width={w} height={h - top} viewBox={`0 0 ${w} ${h - top}`} fill="none" aria-hidden="true">
      <path d={cord} stroke="#b9842a" strokeWidth="1.9" />
      <path d={cord} stroke="#ffe9b4" strokeWidth="1.1" strokeDasharray="1.5 3" />
      {parts.map((x, n) => <path key={x} d="M0-9Q.7-.7 9 0Q.7.7 0 9Q-.7.7-9 0Q-.7-.7 0-9z" fill="#fff6dc" opacity={[1, 0.15, 0.5, 0.1, 0.8][n % 5]} transform={`translate(${x + 45} 7.5)`} />)}
    </svg>
  );
}

/** PlayHat is the snow and the Santa hat on the preview's Play button, which it fills. */
export function PlayHat() {
  return (
    <>
      <svg className="scr-snow" viewBox="0 0 97 43" preserveAspectRatio="none" aria-hidden="true">
        <path d="M3.6 9.5L6.2 4.3L10.5 0.0L16.3 -1.8L22.2 -2.2L27.6 -2.3L33.1 -2.2L38.5 -1.7L44.0 -1.1L49.4 -0.9L54.8 -1.5L60.3 -2.4L65.7 -3.1L71.2 -3.1L76.8 -2.7L82.7 -1.3L87.9 1.6L91.7 6.1L93.4 9.5L93.4 9.5L89.1 6.2L84.8 3.4L79.9 1.8L74.8 1.3L69.4 1.3L63.9 1.3L58.5 1.6L53.0 2.8L47.6 2.7L42.2 1.6L36.7 1.3L31.3 1.3L25.8 1.3L20.4 1.3L15.4 2.2L11.0 4.8L6.6 7.3L3.6 9.5z" fill="#fff" />
      </svg>
      <svg className="scr-hat" viewBox="0 0 50 34" aria-hidden="true">
        <path d="M6 25C8 12 17 3.5 27 4c8.5.4 14 6 16.5 13.5-3.5-3.3-6.5-4.3-9.5-3.8 1.8 3.4 2.4 7 2 11.3z" fill="#d8352f" />
        <path d="M34 13.7c-3.2-3.6-7.2-5-11.5-4.7 5 .9 8.3 3.3 9.6 7.3.9 2.9.9 5.8.4 8.7h3.5c.4-4.3-.2-7.9-2-11.3z" fill="#a9211d" />
        <rect x="2.5" y="22.5" width="37.5" height="9" rx="4.5" fill="#fff" />
        <circle cx="44" cy="19.5" r="4.7" fill="#fff" />
      </svg>
    </>
  );
}
