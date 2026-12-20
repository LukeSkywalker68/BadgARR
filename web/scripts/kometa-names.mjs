// Writes src/site/maker/kometaNames.ts: the names of Kometa's streaming,
// network and studio logos (github.com/Kometa-Team/Default-Images) at one
// commit. Only the names are kept; the images load from GitHub when used.
//
// To move to a newer commit (from web/):
//   git clone --filter=blob:none --no-checkout https://github.com/Kometa-Team/Default-Images /tmp/kometa
//   git -C /tmp/kometa -c core.quotepath=off ls-tree -r --name-only <commit> > /tmp/kometa-files.txt
//   node scripts/kometa-names.mjs <commit> /tmp/kometa-files.txt > src/site/maker/kometaNames.ts
import { readFileSync } from "node:fs";

const [commit, list] = process.argv.slice(2);
if (!/^[0-9a-f]{40}$/.test(commit || "") || !list) {
  console.error("usage: node scripts/kometa-names.mjs <commit> <file list>");
  process.exit(2);
}
const files = new Set(readFileSync(list, "utf8").split("\n"));
const out = {};
for (const set of ["streaming", "network", "studio"]) {
  const names = [];
  for (const f of files) {
    const m = f.match(new RegExp(`^${set}/logos/([^/]+)\\.png$`));
    // A logo counts when its badge-height versions are there too.
    if (m && files.has(`${set}/overlays/bigger/${m[1]}.png`) && files.has(`${set}/overlays/standard/${m[1]}.png`)) names.push(m[1]);
  }
  out[set] = names.sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));
  if (!names.length) {
    console.error(`no ${set} logos in ${list}`);
    process.exit(1);
  }
}
const lines = (names) => names.map((n) => "    " + JSON.stringify(n) + ",").join("\n");
process.stdout.write(`// Written by scripts/kometa-names.mjs: the logos in Kometa's Default-Images
// (https://github.com/Kometa-Team/Default-Images) at this commit. No licence
// is stated there, so BadgARR keeps only the names and loads each image from
// GitHub when it is used. The logos belong to their companies.
export const KOMETA_COMMIT = ${JSON.stringify(commit)};

export const KOMETA_NAMES: Record<"streaming" | "network" | "studio", string[]> = {
  streaming: [
${lines(out.streaming)}
  ],
  network: [
${lines(out.network)}
  ],
  studio: [
${lines(out.studio)}
  ],
};
`);
