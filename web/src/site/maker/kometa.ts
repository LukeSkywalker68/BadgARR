// Kometa's streaming, network and studio logos (Kometa-Team/Default-Images):
// which of Silo's values have one, and their addresses at the commit
// kometaNames.ts names. The images load from GitHub when used; nothing of
// them is kept in BadgARR. Each logo belongs to its company.
import { KOMETA_COMMIT, KOMETA_NAMES } from "./kometaNames";

export type KometaSet = keyof typeof KOMETA_NAMES;
export type KometaLogo = { set: KometaSet; name: string };

export const KOMETA_SOURCE = "https://github.com/Kometa-Team/Default-Images";
const RAW = `https://raw.githubusercontent.com/Kometa-Team/Default-Images/${KOMETA_COMMIT}/`;

/** kometaURL is a logo's address: the full-size logo (for drawing on a
 * plate), the badge (a logo about 100 px tall, for Silo's posters as it is)
 * or a small one for a list. */
export function kometaURL(l: KometaLogo, kind: "logo" | "badge" | "thumb"): string {
  const dir = kind === "logo" ? "/logos/" : kind === "badge" ? "/overlays/bigger/" : "/overlays/standard/";
  return RAW + l.set + dir + encodeURIComponent(l.name) + ".png";
}

/** isKometaURL says whether an image is one of Kometa's (from this set). */
export const isKometaURL = (url: string) => url.startsWith(RAW);

/** kometaKey compares names the way people write them: no case, accents or
 * punctuation, "&" as "and", and "+" kept (Apple TV is not Apple TV+). */
export function kometaKey(s: string): string {
  return s
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .toLowerCase()
    .replace(/&/g, " and ")
    .replace(/\bplus\b/g, "+")
    .replace(/[^a-z0-9+]+/g, " ")
    .replace(/ ?\+ ?/g, "+") // one space at most: the line above
    .trim();
}

// Names Silo (from TMDB) and Kometa write differently.
const ALIASES: Record<string, string> = {
  "amazon prime video": "prime video",
  "amazon video": "prime video",
  "warner bros": "warner bros pictures",
  "warner bros entertainment": "warner bros pictures",
};

let index: Record<KometaSet, Map<string, string>> | null = null;
function byKey() {
  if (!index) {
    const build = (names: string[]) => new Map(names.map((n) => [kometaKey(n), n]));
    index = { streaming: build(KOMETA_NAMES.streaming), network: build(KOMETA_NAMES.network), studio: build(KOMETA_NAMES.studio) };
  }
  return index;
}

/** kometaFind is the Kometa logo for one of Silo's values: a network's from
 * Kometa's networks, then its streaming services, then its studios; a
 * studio's from its studios first. null when Kometa has none. */
export function kometaFind(badge: string, value: string): KometaLogo | null {
  const order: KometaSet[] = badge === "studio" ? ["studio", "streaming", "network"] : ["network", "streaming", "studio"];
  let k = kometaKey(value);
  k = ALIASES[k] || k;
  for (const set of order) {
    const name = byKey()[set].get(k);
    if (name) return { set, name };
  }
  return null;
}
