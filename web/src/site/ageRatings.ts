// The official age rating marks the web player puts on Silo's age rating
// chip (agerating.go, webplayer.js), from age-rating-kit and Wikimedia
// Commons: see src/assets/agerating/NOTICE. Every country's marks are used;
// the user picks the country put first for a rating several share.
import data from "../assets/agerating/boards.json";

const files = import.meta.glob("../assets/agerating/*/*.svg", { eager: true, query: "?no-inline", import: "default" }) as Record<string, string>;

/** ratio: the mark's own width over its height, when the file has more beside it (the MPA's ®): shown cropped. */
export type AgeCode = { code: string; label: string; description: string; aliases: string[]; ratio?: number };
export type AgeSystem = { id: string; name: string; aliases: string[]; codes: AgeCode[] };
/** from: where the board's marks come from when not age-rating-kit (the Philippines': Wikimedia Commons). */
export type AgeBoard = { id: string; country: string; sample: string; credit?: string; from?: string; languages: string[]; systems: AgeSystem[] };
export type AgeMarkPic = { key: string; src: string; label: string; title: string; ratio?: number };

export const AGE_BOARDS = data.boards as AgeBoard[];
export const DEFAULT_AGE_BOARD = "us";
export const AGE_KIT_URL = "https://mrcanelas.github.io/age-rating-kit";

export function ageBoard(id: string | undefined): AgeBoard {
  return AGE_BOARDS.find((b) => b.id === id) || AGE_BOARDS.find((b) => b.id === DEFAULT_AGE_BOARD)!;
}


/** ageBoardMarks are a board's marks, in the board's order. */
export function ageBoardMarks(b: AgeBoard): AgeMarkPic[] {
  const out: AgeMarkPic[] = [];
  for (const s of b.systems) {
    for (const c of s.codes) {
      const src = files[`../assets/agerating/${s.id}/${c.code}.svg`];
      if (src) out.push({ key: s.id + "/" + c.code, src, label: c.label, title: `${s.name} ${c.label}${c.description ? ": " + c.description : ""}`, ratio: c.ratio });
    }
  }
  return out;
}

/** ageMarkStyle crops a mark to itself, at the height h (a CSS length). */
export function ageMarkStyle(m: AgeMarkPic, h: string): React.CSSProperties | undefined {
  return m.ratio ? { width: `calc(${h} * ${m.ratio})`, objectFit: "cover", objectPosition: "left center" } : undefined;
}

/** ageSampleMark is the mark the preview shows for a board (PG-13 for the US). */
export function ageSampleMark(b: AgeBoard): AgeMarkPic | undefined {
  const marks = ageBoardMarks(b);
  return marks.find((m) => m.key.endsWith("/" + b.sample)) || marks[0];
}
