// Role-based checks on the real render (DESIGN.md 9, improvement plan section 3).
// Each window below is one of the 8 reference windows of the screen-size plan.
// Run: CC_E2E_SERVER=<createcode-server.exe> CC_E2E_DESKTOP=<createcode-desktop.exe> npm run e2e
// (build the frontend first). The global setup starts an isolated server with a
// temp database and a loopback fake model; nothing reaches the real ~/.createcode.
import { defineConfig } from "@playwright/test";

export const WINDOWS = [
  { name: "phone-390x844", width: 390, height: 844 },
  { name: "fhd150-third-427x672", width: 427, height: 672 },
  { name: "fhd-third-640x1032", width: 640, height: 1032 },
  { name: "fhd-quarter-960x516", width: 960, height: 516 },
  { name: "fhd-half-960x1032", width: 960, height: 1032 },
  { name: "fhd-two-thirds-1280x1032", width: 1280, height: 1032 },
  { name: "fhd-full-1920x1032", width: 1920, height: 1032 },
  { name: "wqhd-full-2560x1392", width: 2560, height: 1392 },
];

export default defineConfig({
  testDir: "e2e",
  // One shared test server: run in order, one at a time.
  workers: 1,
  fullyParallel: false,
  retries: 0,
  timeout: 150_000,
  expect: { timeout: 20_000 },
  reporter: [["list"], ["html", { open: "never", outputFolder: "e2e-report" }]],
  outputDir: "test-results",
  globalSetup: "./e2e/global-setup.ts",
  use: {
    trace: "retain-on-failure",
    reducedMotion: "reduce",
    colorScheme: "light",
  },
  projects: WINDOWS.map((w) => ({ name: w.name, use: { viewport: { width: w.width, height: w.height } } })),
});
