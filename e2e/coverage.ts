import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import type { Page } from "@playwright/test";
import { CoverageReport } from "monocart-coverage-reports";

const coverage = resolve(dirname(fileURLToPath(import.meta.url)), "../coverage");
const outputDir = resolve(coverage, "client");
/** The hub writes its own coverage here when it stops. */
export const goCoverage = resolve(coverage, "go-e2e");

/** The workers write raw data in the same folder. The setup makes one report of it. */
export const report = () =>
  new CoverageReport({
    outputDir,
    name: "Tutti client",
    logging: "error",
    reports: [["html"], ["json-summary"], ["json"], ["text", { skipFull: true }]],
    cleanCache: false,
  });

/** Saves which code of the client a page runs. The result saves the last part. */
export function record(page: Page) {
  const save = async () => {
    if (page.isClosed()) return; // The test closed it, for example to go offline.
    // The build for the tests counts in this variable. The product has no such code.
    const data = await page.evaluate(() => (window as { __coverage__?: object }).__coverage__);
    if (data) await report().add(data);
  };
  // A new page starts from zero, so save the data of the old one before.
  const { reload, goto } = page;
  page.reload = async (...args) => {
    await save();
    return reload.apply(page, args);
  };
  page.goto = async (...args) => {
    await save();
    return goto.apply(page, args);
  };
  return save;
}
