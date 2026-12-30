import { Icon } from "../../shared/icons";
import type { CatalogPack } from "../types";
import { backFor } from "./films";

/** PackTop is the head of a pack's page: its name on its picture, what it
 * is, and what to do with it. */
export function PackTop({ url, name, info, count, fav, making, onApply, onCustomize, onStar, onCopy }: {
  url: string; name: string; info: CatalogPack | null; count: number; fav: boolean; making: boolean;
  onApply: () => void; onCustomize: () => void; onStar: () => void; onCopy: () => void;
}) {
  const back = backFor(url);
  return (
    <header className="n-bill n-packtop n-full">
      <div className="n-back" aria-hidden="true" style={{ backgroundImage: `url("${back.src}")`, backgroundPosition: back.at }} />
      <div className="n-bill-in">
        <div className="n-bt">
          <a className="n-up" href="#/">‹ Packs</a>
          <h1>{name}</h1>
          <p>{info?.note ? info.note + ". " : ""}{count} badges{info ? ` by ${info.creator}` : ""}.</p>
          <div className="n-btns">
            <button className="btn primary lg" onClick={onApply}><Icon name="sync" />Apply to Silo</button>
            <button className="btn lg" onClick={onCustomize} disabled={making}>{making ? "Making the profile…" : "Customize first"}</button>
            <button className={"btn lg n-fav" + (fav ? " on" : "")} aria-pressed={fav} aria-label={"Favorite " + name} title={fav ? "Remove from favorites" : "Add to favorites"} onClick={onStar}><Icon name="star" /></button>
            <button className="btn lg n-fav" onClick={onCopy} aria-label="Copy badge URL" title="Copy badge URL"><Icon name="copy" /></button>
            {info?.creatorUrl && <a className="btn lg n-fav" href={info.creatorUrl} target="_blank" rel="noopener" aria-label="About the creator" title="About the creator"><Icon name="ext" /></a>}
          </div>
        </div>
      </div>
    </header>
  );
}
