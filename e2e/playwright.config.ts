import { defineConfig, devices } from "@playwright/test";

export default defineConfig({
  testDir: ".",
  outputDir: "test-results",
  globalSetup: "./setup.ts",
  fullyParallel: true,
  // Each test starts its own hub and database. See hub.ts.
  // A runner of GitHub has 2 cores.
  // A machine of GitHub has 4 processors for a public repository.
  workers: process.env.CI ? 3 : 4,
  // A reload costs a slow runner five seconds, because it also saves the coverage.
  timeout: process.env.CI ? 60_000 : 30_000,
  forbidOnly: !!process.env.CI,
  reporter: [["list"], ["html", { open: "never", outputFolder: "playwright-report" }]],
  use: {
    ...devices["Desktop Chrome"],
    trace: "retain-on-failure",
    launchOptions: {
      args: [
        // A tone in place of the microphone, for the voice messages.
        "--use-fake-device-for-media-stream",
        "--use-fake-ui-for-media-stream",
        // Linux makes each letter a whole number of pixels wide. A text then has a different width than on a Mac.
        "--font-render-hinting=none",
      ],
    },
  },
});
