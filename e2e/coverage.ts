import { readdirSync, readFileSync, rmSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import type { Page } from "@playwright/test";
import coverageLibrary from "istanbul-lib-coverage";
import { CoverageReport } from "monocart-coverage-reports";

const coverage = resolve(dirname(fileURLToPath(import.meta.url)), "../coverage");
const outputDir = resolve(coverage, "client");
/** The hub writes its own coverage here when it stops. */
export const goCoverage = resolve(coverage, "go-e2e");

/** The workers write raw data in the same folder. */
export const report = () =>
  new CoverageReport({
    outputDir,
    name: "Tutti client",
    logging: "error",
    reports: [["html"], ["json-summary"], ["json"], ["text", { skipFull: true }]],
    cleanCache: false,
  });

/** Makes one report of all the raw data. */
export async function makeReport() {
  // All the files together are larger than the memory of Node, so add them one by one.
  const sum = coverageLibrary.createCoverageMap();
  const raw = resolve(outputDir, ".cache");
  for (const name of readdirSync(raw)) {
    const file = resolve(raw, name);
    sum.merge(JSON.parse(readFileSync(file, "utf8")).data);
    rmSync(file);
  }
  await report().add(sum.toJSON());
  await report().generate();
}

/** Saves which code of the client a page runs. The result saves the last part. */
export function record(page: Page) {
  const save = async () => {
    if (page.isClosed()) return; // The test closed it, for example to go offline.
    // The build for the tests counts in this variable. The product has no such code.
    const parts = await page.evaluate(() => {
      const w = window as { __coverage__?: object; __before__?: object };
      return [w.__coverage__, w.__before__];
    });
    for (const data of parts) if (data) await report().add(data);
  };
  // The app also loads its page again, for example after a log out. The storage
  // of the tab stays then.
  const kept = page.addInitScript(() => {
    if (window !== top || !location.protocol.startsWith("http")) return;
    const w = window as { __coverage__?: object; __before__?: object };
    const before = sessionStorage.getItem("coverage");
    if (before) w.__before__ = JSON.parse(before);
    sessionStorage.removeItem("coverage");
    addEventListener("pagehide", () => {
      if (w.__coverage__) sessionStorage.setItem("coverage", JSON.stringify(w.__coverage__));
    });
  });
  // A new page starts from zero, so save the data of the old one before.
  const { reload, goto } = page;
  page.reload = async (...args) => {
    await save();
    return reload.apply(page, args);
  };
  page.goto = async (...args) => {
    await kept;
    await save();
    return goto.apply(page, args);
  };
  return save;
}
