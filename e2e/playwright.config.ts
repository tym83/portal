import { defineConfig, devices } from "@playwright/test";

// The scenarios run on a stand with a real CRM and a mail catcher; see
// README.md, "Browser scenarios". They share one CRM, so they go in turn.
export default defineConfig({
  testDir: ".",
  workers: 1,
  fullyParallel: false,
  timeout: 90_000,
  expect: { timeout: 15_000 },
  reporter: [["list"], ["json", { outputFile: "results/results.json" }]],
  outputDir: "results/traces",
  use: { baseURL: process.env["PORTAL_URL"], trace: "retain-on-failure", ignoreHTTPSErrors: false, locale: "en-GB" },
  projects: [
    { name: "computer", use: { ...devices["Desktop Chrome"], viewport: { width: 1280, height: 800 } } },
    // A phone has no Tab key, and one flood is enough: both share the limit
    // of the network the scenarios come from.
    { name: "phone", grepInvert: /@keyboard|@flood/, use: { ...devices["Pixel 7"], viewport: { width: 360, height: 740 } } },
  ],
});
