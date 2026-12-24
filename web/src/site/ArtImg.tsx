import { useEffect, useRef, useState } from "react";
import { artSrc, fallback, isMade } from "./art";
import type { Assignment, Look } from "./types";

/** ArtImg is one of a long list's badges, as Silo will get it. It is asked
 * for only once it comes near the screen: a big profile has more than a
 * hundred. The browser sees to that for an image with an address; a badge
 * made here has none, and is sent to be drawn when it comes near. */
export function ArtImg({ a, look }: { a: Assignment; look: Look | null }) {
  const raw = a.imageData || a.imageURL;
  const sent = !!a.imageData || isMade(a.imageURL);
  const img = useRef<HTMLImageElement>(null);
  const [near, setNear] = useState(false);
  useEffect(() => {
    if (!sent || near || !img.current) return;
    const watch = new IntersectionObserver((seen) => seen.some((e) => e.isIntersecting) && setNear(true), { rootMargin: "800px 0px" });
    watch.observe(img.current);
    return () => watch.disconnect();
  }, [sent, near]);
  return <img ref={img} className="bimg" loading="lazy" src={sent && !near ? raw : artSrc(a, look)} onError={fallback(raw)} alt={a.name} />;
}
