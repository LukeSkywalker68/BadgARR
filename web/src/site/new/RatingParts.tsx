import { useState, type ReactNode } from "react";

const PARTS = [
  { id: "ratings", label: "Ratings" },
  { id: "title", label: "Title pages" },
  { id: "badges", label: "Badges" },
  { id: "apps", label: "Silo's apps" },
  { id: "christmas", label: "Christmas and New Year" },
  { id: "setup", label: "Set up" },
] as const;
type Part = (typeof PARTS)[number]["id"];

/** RatingParts is the Rating Icons page in the new design: one part at a
 * time, beside a preview that stays in view. */
export function RatingParts({ parts, preview }: { parts: Record<Part, ReactNode>; preview: ReactNode }) {
  const [shown, setShown] = useState<Part>("ratings");
  return (
    <>
      <nav className="n-tabs" aria-label="Parts of this page">
        {PARTS.map((p) => (
          <button key={p.id} className={shown === p.id ? "on" : ""} aria-current={shown === p.id ? "true" : undefined} onClick={() => setShown(p.id)}>{p.label}</button>
        ))}
      </nav>
      <div className="n-rt">
        <div className="n-list">{parts[shown]}</div>
        <aside className="n-pv" aria-label="Preview">{preview}</aside>
      </div>
    </>
  );
}
