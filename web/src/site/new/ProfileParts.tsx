import { useState, type ReactNode } from "react";
import { Icon } from "../../shared/icons";

type Part = "order" | "size" | "look" | "coverage" | "more";
const PARTS: { id: Part; label: string }[] = [
  { id: "order", label: "Order" },
  { id: "size", label: "Badge size" },
  { id: "look", label: "Badge look" },
  { id: "coverage", label: "Coverage" },
  { id: "more", label: "More" },
];

// The part shown stays shown while you move between a profile and its history.
let last = "all";

/** ProfileParts is a profile in the new design: its parts in a menu, the one
 * chosen beside it, and a preview that stays in view. */
export function ProfileParts({ id, pct, badges, values, valuesHead, parts, preview }: {
  id: number; pct: string; badges: { id: string; label: string; total: number; has: number }[];
  values: (only?: string, find?: string) => ReactNode; valuesHead: ReactNode; parts: (go: (badge: string) => void) => Record<Part, ReactNode>; preview: ReactNode;
}) {
  const [shown, setShown] = useState(last);
  const [find, setFind] = useState("");
  const isPart = (v: string): v is Part => PARTS.some((p) => p.id === v);
  const here = isPart(shown) || badges.some((b) => b.id === shown) ? shown : "all";
  const go = (v: string) => {
    last = v;
    setShown(v);
    setFind("");
  };
  const item = (v: string, label: string, note?: string) => (
    <button key={v} className={here === v ? "on" : ""} aria-current={here === v ? "true" : undefined} onClick={() => go(v)}>
      {label}{note && <span>{note}</span>}
    </button>
  );
  return (
    <div className="n-cols">
      <nav className="n-cat" aria-label="Parts of this profile">
        {item("all", "All badges", String(badges.reduce((n, b) => n + b.has, 0)))}
        {badges.map((b) => item(b.id, b.label, b.has < b.total ? `${b.has} of ${b.total}` : String(b.has)))}
        <hr />
        {PARTS.map((p) => item(p.id, p.label, p.id === "size" ? pct : undefined))}
        <a href={`#/profile/${id}/history`}>History</a>
      </nav>
      <div className="n-list">
        {isPart(here) ? parts(go)[here] : (
          <>
            <div className="n-listhead">
              <label className="n-find"><Icon name="search" /><input type="search" value={find} onChange={(e) => setFind(e.target.value)} placeholder="Find a badge" aria-label="Find a badge" /></label>
              {valuesHead}
            </div>
            {values(here === "all" ? "" : here, find)}
          </>
        )}
      </div>
      <aside className="n-pv" aria-label="Preview">{preview}</aside>
    </div>
  );
}
