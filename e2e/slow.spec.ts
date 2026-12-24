// Two scenarios wait for the clock: a code runs out after ten minutes, and
// the portal closes after fifteen without the CRM. The second one needs the
// CRM to be stopped while it waits, and started again when it says so.
import { expect, test } from "@playwright/test";

import { access, ask, company, employee, invite, run, signIn } from "./stand.ts";

const minute = 60_000;

test("a code runs out after ten minutes @expired", async ({ page, browser }) => {
  test.setTimeout(15 * minute);
  const tim = await employee(browser, "tim@seller.example");
  await access(tim);
  const made = await company(tim, `Slow ${run} ${test.info().project.name}`, [{ name: "Dora Lind", email: `dora-${run}-${test.info().project.name}@slow.example` }]);
  const [dora] = made.people;
  if (dora === undefined) {
    throw new Error("nobody was made");
  }
  // The address is not at the company's domain, which the dialog asks about.
  await tim.evaluate(
    async ([id, body]) => {
      const r = await fetch(`/api/portal/companies/${id}/invitations`, { method: "POST", headers: { "Content-Type": "application/json" }, body });
      if (!r.ok) {
        throw new Error(await r.text());
      }
    },
    [made.company.id, JSON.stringify({ face: "client", person_id: dora.id, email: dora.email, confirmed_warnings: ["other_domain"] })] as const,
  );
  await page.goto("/");
  const code = await ask(page, dora.email);
  await page.waitForTimeout(10 * minute + 2000);
  await page.getByLabel("Code from the letter").fill(code);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("alert")).toHaveText("This code does not work any more. Send a new one.");
  await page.screenshot({ path: `results/shots/${test.info().project.name}-expired.png`, fullPage: true });
});

test("without the CRM the portal lets nobody in, and comes back by itself @out-of-date", async ({ page, browser }) => {
  test.setTimeout(30 * minute);
  const tim = await employee(browser, "tim@seller.example");
  await access(tim);
  const name = `Late ${run} ${test.info().project.name}`;
  const made = await company(tim, name, [{ name: "Emil Holt", email: `emil@${name.toLowerCase().replaceAll(" ", "-")}.example` }]);
  const [emil] = made.people;
  if (emil === undefined) {
    throw new Error("nobody was made");
  }
  await invite(tim, made.company, emil);
  await signIn(page, emil.email);
  console.log("STOP THE CRM NOW");
  await expect(page.getByRole("heading", { name: "The portal is not available right now" })).toBeVisible({ timeout: 20 * minute });
  await page.screenshot({ path: `results/shots/${test.info().project.name}-unavailable.png`, fullPage: true });
  const stranger = await browser.newPage();
  await stranger.goto(process.env["PORTAL_URL"] ?? "");
  await expect(stranger.getByRole("heading", { name: "The portal is not available right now" })).toBeVisible();
  console.log("START THE CRM NOW");
  await expect(page.getByRole("heading", { name: "Now", exact: true, level: 1 })).toBeVisible({ timeout: 6 * minute });
  await expect(page.getByText("Vera Sales").or(page.getByText("Tim Admin"))).toBeVisible();
});
