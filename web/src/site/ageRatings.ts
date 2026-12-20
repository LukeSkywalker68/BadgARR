// The official age rating marks the web player puts on Silo's age rating
// chip (agerating.go, webplayer.js), from age-rating-kit and Wikimedia
// Commons: see src/assets/agerating/NOTICE. Every country's marks are used;
// the user picks the country put first for a rating several share.
import data from "../assets/agerating/boards.json";

// A mark is an SVG, or a small PNG where the Commons SVG is too heavy.
const files = import.meta.glob("../assets/agerating/*/*.{svg,png}", { eager: true, query: "?no-inline", import: "default" }) as Record<string, string>;

/**
 * ratio: the mark's own width over its height, when the file has more beside it (the MPA's ®): shown cropped.
 * homeAliases: names that mean the rating only on the country's own titles ("19" for R-18 on Filipino ones).
 * credit: the mark's author and licence, when the licence asks for it (CC BY-SA).
 * plate: a round white backing behind a black line mark on a clear background (Turkey's).
 */
export type AgeCode = { code: string; label: string; description: string; aliases: string[]; homeAliases?: string[]; credit?: string; ratio?: number; plate?: boolean };
export type AgeSystem = { id: string; name: string; aliases: string[]; codes: AgeCode[] };
/** from: where the board's marks come from when not age-rating-kit (the Philippines' and South Korea's: Wikimedia Commons). */
export type AgeBoard = { id: string; country: string; sample: string; credit?: string; from?: string; languages: string[]; systems: AgeSystem[] };
export type AgeMarkPic = { key: string; src: string; label: string; title: string; ratio?: number; plate?: boolean };

export const AGE_BOARDS = data.boards as AgeBoard[];
export const DEFAULT_AGE_BOARD = "us";
export const AGE_KIT_URL = "https://mrcanelas.github.io/age-rating-kit";

/** AGE_CREDITS are the marks whose licence asks for credit: "South Korea Restricted Screening: Kuipuru, CC BY-SA 4.0". */
export const AGE_CREDITS = AGE_BOARDS.flatMap((b) => {
  const by = new Map<string, string[]>();
  for (const s of b.systems) for (const c of s.codes) if (c.credit) by.set(c.credit, [...(by.get(c.credit) || []), c.label]);
  return [...by].map(([credit, labels]) => `${b.country} ${labels.join(", ")}: ${credit}`);
});

export function ageBoard(id: string | undefined): AgeBoard {
  return AGE_BOARDS.find((b) => b.id === id) || AGE_BOARDS.find((b) => b.id === DEFAULT_AGE_BOARD)!;
}


/** ageBoardMarks are a board's marks, in the board's order. */
export function ageBoardMarks(b: AgeBoard): AgeMarkPic[] {
  const out: AgeMarkPic[] = [];
  for (const s of b.systems) {
    for (const c of s.codes) {
      const base = `../assets/agerating/${s.id}/${c.code}`;
      const src = files[base + ".svg"] || files[base + ".png"];
      if (!src) continue;
      let title = `${s.name} ${c.label}${c.description ? ": " + c.description : ""}`;
      if (c.homeAliases?.length) title += ` (also ${c.homeAliases.join(" or ")} on titles from this country or in its languages)`;
      if (c.credit) title += ` (${c.credit})`;
      out.push({ key: s.id + "/" + c.code, src, label: c.label, title, ratio: c.ratio, plate: c.plate });
    }
  }
  return out;
}

/** ageMarkStyle crops a mark to itself, at the height h (a CSS length). */
export function ageMarkStyle(m: AgeMarkPic, h: string): React.CSSProperties | undefined {
  const plate = m.plate ? { background: "#fff", borderRadius: "50%" } : {};
  if (m.ratio) return { width: `calc(${h} * ${m.ratio})`, objectFit: "cover", objectPosition: "left center", ...plate };
  return m.plate ? plate : undefined;
}

/** ageSampleMark is the mark the preview shows for a board (PG-13 for the US). */
export function ageSampleMark(b: AgeBoard): AgeMarkPic | undefined {
  const marks = ageBoardMarks(b);
  return marks.find((m) => m.key.endsWith("/" + b.sample)) || marks[0];
}
