import { report } from "./coverage.ts";

// Makes one report from the raw data of several runs. The CI splits the browser
// tests over machines, and each one gives its part of coverage/client/.cache.
await report().generate();
