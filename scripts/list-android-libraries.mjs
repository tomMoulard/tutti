#!/usr/bin/env node
// Writes apps/android/libraries.txt: each library that Firebase Cloud Messaging
// needs, with its checksum. Gradle does the same work in other apps: of each
// library it takes the newest version that another one asks for.
// Run it only for a new version, then read the difference before a commit:
//   scripts/list-android-libraries.mjs 26.0.3
// The versions are at https://firebase.google.com/support/release-notes/android
import { createHash } from "node:crypto";
import { writeFileSync } from "node:fs";

const version = process.argv[2];
if (!/^\d+\.\d+\.\d+$/.test(version ?? "")) throw new Error("Give the version of firebase-messaging");
const places = ["https://dl.google.com/dl/android/maven2", "https://repo1.maven.org/maven2"];
// The same classes are in the library with "-android" in its name.
const twice = new Set(["androidx.datastore:datastore-core-jvm"]);
// play-services-basement 18.10.0 asks for 1.2.0, but uses PendingIntentCompat of 1.10.
const minimum = [{ name: "androidx.core:core", version: "1.10.1" }];

async function load(path) {
  for (const place of places) {
    const res = await fetch(`${place}/${path}`);
    if (res.ok) return { url: `${place}/${path}`, bytes: Buffer.from(await res.arrayBuffer()) };
    if (res.status !== 404) throw new Error(`${place}/${path}: ${res.status}`);
  }
}

const poms = new Map();
const pathOf = (name, v) => {
  const [group, artifact] = name.split(":");
  return `${group.replaceAll(".", "/")}/${artifact}/${v}/${artifact}-${v}`;
};
async function pom(name, v) {
  const path = `${pathOf(name, v)}.pom`;
  if (!poms.has(path)) {
    const file = await load(path);
    if (!file) throw new Error(`${path} is missing`);
    const text = file.bytes.toString().replace(/<!--[\s\S]*?-->/g, "");
    const own = text.replace(/<dependencyManagement>[\s\S]*?<\/dependencyManagement>/g, "");
    const needs = [...own.matchAll(/<dependency>([\s\S]*?)<\/dependency>/g)].map(([, d]) => {
      const get = (tag) => d.match(new RegExp(`<${tag}>\\s*([^<\\s]*)\\s*</${tag}>`))?.[1];
      return {
        name: `${get("groupId")}:${get("artifactId")}`,
        version: get("version")?.replace(/[[\]]/g, ""),
        use: get("scope") ?? "compile",
        optional: get("optional") === "true",
      };
    });
    poms.set(path, {
      kind: own.match(/<packaging>(\w+)</)?.[1] ?? "jar",
      needs: needs.filter((d) => /^(compile|runtime)$/.test(d.use) && !d.optional),
    });
  }
  return poms.get(path);
}

function newer(a, b) {
  const [x, y] = [a, b].map((v) => v.split(/[.-]/).map((n) => (/^\d+$/.test(n) ? Number(n) : -1)));
  for (let i = 0; i < Math.max(x.length, y.length); i++)
    if ((x[i] ?? 0) !== (y[i] ?? 0)) return (x[i] ?? 0) > (y[i] ?? 0);
  return false;
}

// A newer version can need other libraries, so it starts again until no version changes.
let chosen = new Map();
for (let before; before !== JSON.stringify([...chosen].sort()); ) {
  before = JSON.stringify([...chosen].sort());
  const found = new Map();
  const seen = new Set();
  const visit = async ({ name, version: v }) => {
    if (!v) throw new Error(`${name} has no version`);
    if (!found.has(name) || newer(v, found.get(name))) found.set(name, v);
    const use = chosen.get(name) ?? v;
    if (seen.has(`${name}:${use}`)) return;
    seen.add(`${name}:${use}`);
    for (const d of (await pom(name, use)).needs) await visit(d);
  };
  await visit({ name: "com.google.firebase:firebase-messaging", version });
  for (const m of minimum) await visit(m);
  chosen = found;
}

const lines = [];
for (const [name, v] of [...chosen].sort(([a], [b]) => (a < b ? -1 : 1))) {
  const { kind } = await pom(name, v);
  if (kind === "pom" || twice.has(name)) continue;
  const file = await load(`${pathOf(name, v)}.${kind === "aar" ? "aar" : "jar"}`);
  if (!file) throw new Error(`${name}:${v} has no file`);
  lines.push(`${createHash("sha256").update(file.bytes).digest("hex")}  ${file.url}`);
}
writeFileSync(new URL("../apps/android/libraries.txt", import.meta.url), `${lines.join("\n")}\n`);
console.log(`${lines.length} libraries`);
