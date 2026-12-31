#!/usr/bin/env node
// Writes internal/fonts/catalog.txt: the name, the kind, and the weights of each
// font of Google Fonts with Latin letters, the most popular ones first.
import { writeFileSync } from "node:fs";

const kinds = {
  "Sans Serif": "sans",
  Serif: "serif",
  Monospace: "mono",
  Handwriting: "hand",
  Display: "display",
};
const answer = await fetch("https://fonts.google.com/metadata/fonts");
if (!answer.ok) throw new Error(`Google Fonts answers ${answer.status}`);
const { familyMetadataList } = await answer.json();
const lines = familyMetadataList
  .filter((f) => f.subsets.includes("latin") && Object.keys(f.fonts).some((w) => /^\d+$/.test(w)) && !/Barcode|Playwrite .* Guides/.test(f.family))
  .sort((a, b) => a.popularity - b.popularity)
  .map((f) => [f.family, kinds[f.category], Object.keys(f.fonts).filter((w) => /^\d+$/.test(w))].join("|"));
writeFileSync(new URL("../internal/fonts/catalog.txt", import.meta.url), `${lines.join("\n")}\n`);
