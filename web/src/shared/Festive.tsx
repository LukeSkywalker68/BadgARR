import type { ReactElement } from "react";

// The Christmas look of Silo's web player on the preview's laptop, standing
// still: webplayer/christmas.js draws the real one. A change there belongs
// here too.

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
