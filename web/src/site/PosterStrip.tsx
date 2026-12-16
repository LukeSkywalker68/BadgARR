import type { PosterItem } from "./types";
import { posterLabel } from "./posters";

/** PosterStrip lists posters to pick from; custom adds a "Your file name" tile. */
export function PosterStrip({ items, pick, onPick, custom }: { items: PosterItem[]; pick: string; onPick: (id: string) => void; custom?: () => void }) {
  return (
    <div className="pstrip">
      {items.map((p) => (
        <button key={p.id} className={"ptile2" + (pick === p.id ? " on" : "")} onClick={() => onPick(p.id)} title={p.fileName}>
          <span className="thumb">{p.image ? <img src={p.image} alt="" loading="lazy" referrerPolicy="no-referrer" /> : <i>{posterLabel(p)}</i>}</span>
          <span>{posterLabel(p)}</span>
        </button>
      ))}
      {custom && (
        <button className={"ptile2" + (pick === "custom" ? " on" : "")} onClick={custom} title="Test a release or file name of your own">
          <span className="thumb"><i>Your file name</i></span>
          <span>Your file name</span>
        </button>
      )}
    </div>
  );
}
