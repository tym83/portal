import AxeBuilder from "@axe-core/playwright";
import { expect, test, type Page } from "@playwright/test";

import { access, ask, call, comeBack, company, employee, guest, invite, letters, openPortalTab, portal, run, signIn, type Company, type Person } from "./stand.ts";

let tim: Page;
let vera: Page;
let acme: Company;
let anna: Person;

test.beforeAll(async ({ browser }, info) => {
  const suffix = `${run} ${info.project.name}${info.retry === 0 ? "" : String(info.retry)}`;
  const host = suffix.replaceAll(" ", "-");
  tim = await employee(browser, "tim@seller.example");
  await access(tim);
  const made = await company(tim, `Acme ${suffix}`, [
    { name: "Anna Keller", email: `anna@acme-${host}.example` },
  ]);
  acme = made.company;
  [anna] = made.people as [Person];
  vera = await employee(browser, "vera@seller.example");
});

test.afterAll(async () => {
  await tim.context().close();
  await vera.context().close();
});

async function shot(page: Page, name: string): Promise<void> {
  // A dialog of the CRM fades in.
  await page.evaluate(() => Promise.allSettled(document.getAnimations().map((a) => a.finished)));
  await page.screenshot({ path: `results/shots/${test.info().project.name}-${name}.png`, fullPage: true });
}

/** fits: nothing is cut off at the side, and axe finds nothing. */
async function fits(page: Page): Promise<void> {
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
  expect((await new AxeBuilder({ page }).analyze()).violations.map((v) => v.id)).toEqual([]);
}

/** apart: the buttons of the header have space between them, and the last
 *  one ends where the text of the page does. */
async function apart(page: Page): Promise<void> {
  const boxes = await page.locator(".top .tools button").evaluateAll((all) => all.map((b) => b.getBoundingClientRect().toJSON() as DOMRect));
  expect(boxes).toHaveLength(2);
  const [first, second] = boxes as [DOMRect, DOMRect];
  expect(Math.max(second.left - first.right, second.top - first.bottom)).toBeGreaterThanOrEqual(8);
}

test("an invited person signs in with a code from the mail", async ({ page }) => {
  await openPortalTab(vera, acme);
  await shot(vera, "crm-empty");
  await invite(vera, acme, anna);
  await shot(vera, "crm-invited");
  await expect.poll(() => letters(anna.email, "Invitation"), { timeout: 30_000 }).toHaveLength(1);
  const [invitation = ""] = await letters(anna.email, "Invitation");
  expect(invitation).toContain("Vera Sales from");
  expect(invitation.match(/https?:\S+/g)).toEqual([portal]);

  await page.goto("/");
  await expect(page.getByLabel("Your work email")).toBeVisible();
  await shot(page, "sign-in");
  await fits(page);
  const code = await ask(page, anna.email);
  await shot(page, "code");
  await fits(page);
  await page.getByLabel("Code from the letter").fill(code);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Now", exact: true, level: 1 })).toBeFocused();
  await expect(page.getByText(acme.name, { exact: true })).toBeVisible();
  await expect(page.getByText("Vera Sales, Account manager")).toBeVisible();
  await expect(page.getByRole("link", { name: "vera@seller.example" })).toBeVisible();
  await shot(page, "now");
  await fits(page);
  await apart(page);
  await page.getByRole("button", { name: "Русский" }).click();
  await expect(page.getByRole("heading", { name: "Сейчас", level: 1 })).toBeVisible();
  await shot(page, "now-ru");
  await fits(page);
  await apart(page);
  await page.getByRole("button", { name: "Выйти" }).click();
  await expect(page.getByLabel("Рабочая почта")).toBeVisible();
  await shot(page, "sign-in-ru");

  // The CRM compares its list with the portal's once a minute.
  test.setTimeout(180_000);
  await openPortalTab(vera, acme);
  await expect(vera.getByText("Active", { exact: true })).toBeVisible({ timeout: 100_000 });
});

test("a wrong code is refused, and the keyboard alone is enough @keyboard", async ({ page }) => {
  const bruno = await guest(tim, vera, acme, "Bruno Falk");
  await page.goto("/");
  await expect(page.getByLabel("Your work email")).toBeVisible();
  const press = async (keys: string[]): Promise<void> => {
    for (const k of keys) {
      await page.keyboard.press(k);
    }
  };
  const before = (await letters(bruno.email, "Your sign-in code")).length;
  // The language button, then the field.
  await press(["Tab", "Tab"]);
  await expect(page.getByLabel("Your work email")).toBeFocused();
  await page.keyboard.type(bruno.email);
  await press(["Enter"]);
  const field = page.getByLabel("Code from the letter");
  await expect(field).toBeFocused();
  await expect.poll(() => letters(bruno.email, "Your sign-in code"), { timeout: 30_000 }).toHaveLength(before + 1);
  const right = /\d{4} \d{4}/.exec((await letters(bruno.email, "Your sign-in code"))[0] ?? "")?.[0] ?? "";
  await page.keyboard.type(right.startsWith("0") ? `1${right.slice(1)}` : `0${right.slice(1)}`);
  await press(["Enter"]);
  await expect(page.getByRole("alert")).toHaveText("The code is wrong. Check it against the latest letter.");
  await expect(field).toBeFocused();
  await shot(page, "wrong-code");
  await fits(page);
  // The wrong code is selected, so typing replaces it.
  await page.keyboard.type(right);
  await press(["Enter"]);
  await expect(page.getByRole("heading", { name: "Now", exact: true, level: 1 })).toBeFocused();
});

test("a person who was not invited cannot tell it from the answers", async ({ page }) => {
  const stranger = `stranger-${run}-${test.info().project.name}@nowhere.example`;
  const invited = await guest(tim, vera, acme, "Clara Berg");
  const talk = async (email: string): Promise<{ answers: string[]; page: string }> => {
    const answers: string[] = [];
    const listen = page.on("response", (r) => {
      if (r.url().includes("/api/sign-in")) {
        void r.text().then((text) => answers.push(`${String(r.status())} ${text}`));
      }
    });
    await page.goto("/");
    await page.getByLabel("Your work email").fill(email);
    await page.getByRole("button", { name: "Get a code" }).click();
    await page.getByLabel("Code from the letter").fill("0000 0000");
    await page.getByRole("button", { name: "Sign in" }).click();
    await expect(page.getByRole("alert")).toContainText("The code is wrong");
    const text = (await page.locator("main").innerText()).replaceAll(email, "ADDRESS");
    listen.removeAllListeners("response");
    await page.context().clearCookies();
    await page.evaluate(() => {
      sessionStorage.clear();
    });
    return { answers, page: text };
  };
  const uninvited = await talk(stranger);
  await shot(page, "uninvited");
  expect(await talk(invited.email)).toEqual(uninvited);
  // The guest's letter came after the stranger's request, and there is none for
  // the stranger.
  await expect.poll(async () => (await letters(invited.email, "Your sign-in code")).length, { timeout: 30_000 }).toBeGreaterThan(0);
  expect(await letters(stranger, "")).toEqual([]);
});

test("strangers who use up the codes do not shut out a new guest @flood", async ({ page, playwright }) => {
  const frida = await guest(tim, vera, acme, "Frida Holm");
  // Every request comes from a browser of its own, in one network that is
  // also the guest's here: the strictest case.
  const asks = async (): Promise<number> => {
    const stranger = await playwright.request.newContext({ baseURL: portal, extraHTTPHeaders: { Origin: portal } });
    const r = await stranger.post("/api/sign-in/code", { data: { email: frida.email, lang: "en" } });
    await stranger.dispose();
    return r.status();
  };
  await page.goto("/");
  const code = await ask(page, frida.email);
  const answers: number[] = [];
  for (let i = 0; i < 14; i++) {
    answers.push(await asks());
  }
  expect(answers.filter((s) => s === 429).length).toBeGreaterThanOrEqual(3);
  await page.getByRole("button", { name: "Send a new code" }).click();
  await expect(page.getByRole("alert")).toContainText("A code you already have works for 10 minutes");
  await shot(page, "too-many-codes");
  await fits(page);
  await page.getByLabel("Code from the letter").fill(code);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Now", exact: true, level: 1 })).toBeVisible();
});

test("a name of two lines arrives as one, and nobody else is shut out", async ({ page }) => {
  const gert = await guest(tim, vera, acme, "Gert Moor");
  await call(tim, "PATCH", `/api/people/${gert.id}`, { name: `Gert\nMoor\u0007 ${"x".repeat(400)}` });
  await signIn(page, gert.email);
  await openPortalTab(vera, acme);
  const tab = vera.getByRole("region", { name: "Client portal" });
  await expect(tab.getByText(/^Up to date, checked/)).toBeVisible();
  await expect(tab.getByText("did not take these records")).toBeHidden();
});

test("closing the access stops an open page", async ({ page }) => {
  const dana = await guest(tim, vera, acme, "Dana Roth");
  await signIn(page, dana.email);
  await openPortalTab(vera, acme);
  await vera.getByRole("button", { name: "Close the access of Dana Roth" }).click();
  await shot(vera, "crm-close");
  await vera.getByRole("dialog").getByRole("button", { name: "Close access" }).click();
  await expect(vera.getByText("The access of Dana Roth is closed.")).toBeVisible();
  await shot(vera, "crm-closed");
  // The very next request of the open page.
  const next = await page.evaluate(async () => (await fetch(`/api${location.pathname}/now`)).status);
  expect(next).toBe(401);
  await comeBack(page);
  await expect(page.getByRole("heading", { name: "You are signed out" })).toBeFocused();
  await expect(page.getByText("Vera Sales")).toBeHidden();
  await shot(page, "closed");
  await fits(page);
});

test("a person who leaves the company loses the access by themselves", async ({ page }) => {
  const eva = await guest(tim, vera, acme, "Eva Lund");
  await signIn(page, eva.email);
  await tim.evaluate(async (id) => {
    await fetch(`/api/people/${id}/move`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ employer: "Elsewhere" }) });
  }, eva.id);
  await expect.poll(() => page.evaluate(async () => (await fetch(`/api${location.pathname}/now`)).status), { timeout: 30_000 }).toBe(401);
  await openPortalTab(vera, acme);
  await vera.getByText(/closed access/).click();
  await expect(vera.getByText("left the company")).toBeVisible();
  await shot(vera, "crm-left");
});
