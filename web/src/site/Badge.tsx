import { nuvioColor } from "../shared/format";
import type { Filter, Look } from "./types";
import { artURL, fallback, plateOf } from "./art";

/** Badge draws a Nuvio badge: its image (drawn the way Silo gets it when a
 * look is given), or its text tag in its colours. */
export function Badge({ f, look }: { f: Filter; look?: Look | null }) {
  if (f.imageURL)
    return <img className="bimg" loading="lazy" src={artURL(f.imageURL, plateOf(f), look)} onError={fallback(f.imageURL)} alt={f.name} title={f.name} />;
  const style = f.tagStyle || "filled";
  const bg = /filled/.test(style) ? nuvioColor(f.tagColor) : "transparent";
  const bd = /bordered/.test(style) ? nuvioColor(f.borderColor) : "";
  return (
    <span className="ttag" style={{ background: bg || "#333", color: nuvioColor(f.textColor) || "#fff", border: bd ? `1.5px solid ${bd}` : undefined }}>
      {f.name}
    </span>
  );
}
