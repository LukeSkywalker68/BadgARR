import { useFilms } from "./tiles";

const ROWS = 5, COLUMNS = 11; // enough to fill the widest screens
const SHIFT = 3; // titles a row starts later, so a poster never has itself for a neighbour

/** Wall is the new design's backdrop: the titles' posters side by side,
 * tilted and dimmed. */
export function Wall() {
  const films = useFilms().filter((f) => f.image);
  if (!films.length) return null;
  return (
    <div className="n-wall" aria-hidden="true">
      <div>
        {Array.from({ length: ROWS }, (_, r) => (
          <p key={r}>
            {Array.from({ length: COLUMNS }, (_, c) => <img key={c} src={films[(c + r * SHIFT) % films.length].image} alt="" decoding="async" referrerPolicy="no-referrer" />)}
          </p>
        ))}
      </div>
    </div>
  );
}
