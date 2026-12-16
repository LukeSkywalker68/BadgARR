// Flags for the badge maker: flag-icons (MIT, github.com/lipis/flag-icons),
// served by BadgARR itself. Each flag is its own file, downloaded only when
// it is shown.
const ROOT = "/node_modules/flag-icons/";
const wide = import.meta.glob("/node_modules/flag-icons/flags/4x3/*.svg", { eager: true, query: "?no-inline", import: "default" }) as Record<string, string>;
const square = import.meta.glob("/node_modules/flag-icons/flags/1x1/*.svg", { eager: true, query: "?no-inline", import: "default" }) as Record<string, string>;
const list = Object.values(import.meta.glob("/node_modules/flag-icons/country.json", { eager: true, import: "default" }))[0] as { code: string; name: string }[];

export type Flag = { code: string; name: string; wide: string; square: string };

export const FLAGS: Flag[] = list
  .map((c) => ({ code: c.code, name: c.name, wide: wide[`${ROOT}flags/4x3/${c.code}.svg`], square: square[`${ROOT}flags/1x1/${c.code}.svg`] }))
  .filter((f) => f.wide && f.square)
  .sort((a, b) => a.name.localeCompare(b.name));
