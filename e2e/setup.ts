import { mkdirSync, rmSync } from "node:fs";
import { goCoverage, report } from "./coverage.ts";

/** Removes the coverage of the last run, and makes the report after the tests. */
export default async function setup() {
  rmSync(goCoverage, { recursive: true, force: true });
  mkdirSync(goCoverage, { recursive: true });
  report().cleanCache();
  return async () => {
    await report().generate();
  };
}
