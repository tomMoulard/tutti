import { mkdirSync, rmSync } from "node:fs";
import { goCoverage, makeReport, report } from "./coverage.ts";

/** Removes the coverage of the last run, and makes the report after the tests. */
export default async function setup() {
  rmSync(goCoverage, { recursive: true, force: true });
  mkdirSync(goCoverage, { recursive: true });
  report().cleanCache();
  return async () => {
    // A part of the tests keeps its raw data, and report.ts makes the report
    // from all the parts.
    if (!process.env.TUTTI_TEST_PARTS) await makeReport();
  };
}
