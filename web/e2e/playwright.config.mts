import { defineConfig } from "@playwright/test";

/** Run through e2e/run.mjs, which starts the fake index and a production server for each mode, then runs this. */
const mode = process.env.E2E_MODE ?? "current";

export default defineConfig({
  testDir: ".",
  outputDir: `../test-results/${mode}`,
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: 0,
  workers: process.env.CI ? 4 : 6,
  timeout: 60_000,
  expect: { timeout: 10_000 },
  reporter: [[process.env.CI ? "github" : "line"], ["html", { open: "never", outputFolder: `../playwright-report/${mode}` }]],
  use: {
    baseURL: `http://127.0.0.1:${process.env.E2E_PORT ?? 3100}`,
    browserName: "chromium",
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
    // Each context would install the service worker and its offline shell on its first visit; pwa.spec allows it.
    serviceWorkers: "block",
  },
  // The phone asks for less motion too, so the suite checks that pages honour it.
  projects: [
    { name: "desktop", use: { viewport: { width: 1280, height: 900 } } },
    { name: "phone", use: { viewport: { width: 390, height: 844 }, deviceScaleFactor: 3, isMobile: true, hasTouch: true, reducedMotion: "reduce" } },
  ],
});
