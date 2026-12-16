import { nuvioColor } from "../shared/format";
import type { Filter } from "./types";

/** Badge draws a Nuvio badge: its image, or its text tag in its colours. */
export function Badge({ f }: { f: Filter }) {
  if (f.imageURL) return <img className="bimg" loading="lazy" src={f.imageURL} alt={f.name} title={f.name} />;
  const style = f.tagStyle || "filled";
  const bg = /filled/.test(style) ? nuvioColor(f.tagColor) : "transparent";
  const bd = /bordered/.test(style) ? nuvioColor(f.borderColor) : "";
  return (
    <span className="ttag" style={{ background: bg || "#333", color: nuvioColor(f.textColor) || "#fff", border: bd ? `1.5px solid ${bd}` : undefined }}>
      {f.name}
    </span>
  );
}
