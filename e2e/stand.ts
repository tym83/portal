// The people and the machines of the stand: the employees in the CRM, the
// mail catcher and the guests. Every name here is invented.
import { expect, type Browser, type BrowserContext, type Page } from "@playwright/test";

function setting(name: string): string {
  const v = process.env[name];
  if (v === undefined || v === "") {
    throw new Error(`${name} is not set; see README.md, "Browser scenarios"`);
  }
  return v;
}

export const portal = setting("PORTAL_URL");
const crm = setting("CRM_URL");
const mail = setting("MAIL_URL");
const password = setting("STAND_PASSWORD");

/** One run has its own company and guests, so runs do not disturb each
 *  other and nothing has to be cleaned up before the next one. */
export const run = Date.now().toString(36);

export interface Person {
  id: string;
  name: string;
  email: string;
}

export interface Company {
  id: string;
  name: string;
}

/** An employee's browser. Its certificate is of the stand's own authority. */
export async function employee(browser: Browser, email: string): Promise<Page> {
  const context = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1360, height: 900 } });
  const page = await context.newPage();
  await page.goto(`${crm}/auth/login/oidc`);
  await page.getByPlaceholder("email address").fill(email);
  await page.getByPlaceholder("password").fill(password);
  await page.getByRole("button", { name: "Login" }).click();
  await page.waitForURL(`${crm}/**`);
  return page;
}

/** call asks the CRM's API from the employee's own page. */
export async function call<T>(page: Page, method: string, path: string, body?: unknown): Promise<T> {
  const answer = await page.evaluate(
    async ([method, path, body]) => {
      const r = await fetch(path, { method, headers: { "Content-Type": "application/json" }, ...(body === "" ? {} : { body }) });
      return { ok: r.ok, status: r.status, text: await r.text() };
    },
    [method, path, body === undefined ? "" : JSON.stringify(body)] as const,
  );
  if (!answer.ok) {
    throw new Error(`${method} ${path}: ${String(answer.status)} ${answer.text}`);
  }
  return JSON.parse(answer.text) as T;
}

/** The administrator gives Vera the right to manage portals. */
export async function access(admin: Page): Promise<void> {
  await call(admin, "PUT", "/api/access/policy", {
    users: { tim: { name: "Tim Admin", emails: ["tim@seller.example"] }, vera: { name: "Vera Sales", emails: ["vera@seller.example"] } },
    admins: ["tim"],
    bindings: [{ role: "portal", users: ["vera"] }],
    roles: {},
  });
}

export async function company(admin: Page, name: string, people: { name: string; email: string }[]): Promise<{ company: Company; people: Person[] }> {
  const made = await call<Company>(admin, "POST", "/api/companies", { name, domain: `${name.toLowerCase().replaceAll(" ", "-")}.example`, segment: "other" });
  const list: Person[] = [];
  for (const p of people) {
    list.push(await call<Person>(admin, "POST", "/api/people", { ...p, title: "Head of operations", company_id: made.id }));
  }
  return { company: made, people: list };
}

export async function openPortalTab(vera: Page, c: Company): Promise<void> {
  await vera.goto(`${crm}/crm/accounts/${c.id}?tab=portal`);
  await expect(vera.getByRole("heading", { name: "Client portal" })).toBeVisible();
}

/** Vera invites a person through the Portal tab. */
export async function invite(vera: Page, c: Company, p: Person): Promise<void> {
  await openPortalTab(vera, c);
  const tab = vera.getByRole("region", { name: "Client portal" });
  await tab
    .getByRole("button", { name: /^Invite/ })
    .first()
    .click();
  const dialog = vera.getByRole("dialog", { name: "Invite to the client portal" });
  const chosen = dialog.getByRole("button", { name: /^Person: / });
  if (!((await chosen.getAttribute("aria-label")) ?? "").includes(p.name)) {
    await chosen.click();
    await vera.getByRole("option", { name: new RegExp(p.name) }).click();
  }
  await expect(dialog.getByText(p.email).first()).toBeVisible();
  const position = dialog.getByLabel("Position");
  if ((await position.inputValue()) === "") {
    await position.fill("Account manager");
  }
  await dialog.getByRole("button", { name: "Send the invitation" }).click();
  await expect(dialog).toBeHidden({ timeout: 30_000 });
  await expect(tab.getByText(p.name, { exact: true }).first()).toBeVisible();
}

/** guest makes a person of the company and invites them without the
 *  interface, for the scenarios that are about something else. */
export async function guest(admin: Page, vera: Page, c: Company, name: string): Promise<Person> {
  const email = `${name.toLowerCase().replaceAll(" ", ".")}@${c.name.toLowerCase().replaceAll(" ", "-")}.example`;
  const p = await call<Person>(admin, "POST", "/api/people", { name, email, title: "Engineer", company_id: c.id });
  await call(vera, "POST", `/api/portal/companies/${c.id}/invitations`, { face: "client", person_id: p.id, email, title: "Account manager" });
  return p;
}

interface Found {
  messages: { ID: string; Subject: string }[];
}

/** letters are the texts of the mails to an address, the newest first. */
export async function letters(to: string, subject: string): Promise<string[]> {
  const found = (await (await fetch(`${mail}/api/v1/search?query=${encodeURIComponent(`to:"${to}"`)}`)).json()) as Found;
  const texts: string[] = [];
  for (const m of found.messages) {
    if (m.Subject.startsWith(subject)) {
      texts.push(((await (await fetch(`${mail}/api/v1/message/${m.ID}`)).json()) as { Text: string }).Text);
    }
  }
  return texts;
}

const anyCode = /\b\d{4} \d{4}\b/;

/** code waits for the letter after the ones that came before. */
export async function code(to: string, before: number): Promise<string> {
  let texts: string[] = [];
  await expect
    .poll(async () => (texts = await letters(to, "Your sign-in code")).length, { message: `a code for ${to}`, timeout: 30_000 })
    .toBeGreaterThan(before);
  const found = anyCode.exec(texts[0] ?? "");
  if (found === null) {
    throw new Error("the letter has no code");
  }
  return found[0];
}

/** ask enters the address and returns the code from the letter. */
export async function ask(page: Page, email: string): Promise<string> {
  const before = (await letters(email, "Your sign-in code")).length;
  await page.getByLabel("Your work email").fill(email);
  await page.getByRole("button", { name: "Get a code" }).click();
  await expect(page.getByLabel("Code from the letter")).toBeFocused();
  return code(email, before);
}

export async function signIn(page: Page, email: string): Promise<void> {
  await page.goto("/");
  await page.getByLabel("Code from the letter").or(page.getByLabel("Your work email")).waitFor();
  await page.getByLabel("Code from the letter").fill(await ask(page, email));
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Now", exact: true, level: 1 })).toBeVisible();
}

export async function comeBack(page: Page): Promise<void> {
  await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
}

export type { BrowserContext };
