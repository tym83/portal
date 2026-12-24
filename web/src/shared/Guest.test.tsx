import axe from "axe-core";
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { clientTexts } from "../client/texts.ts";
import { App } from "./App.tsx";
import type { Boot, Lang } from "./boot.ts";
import { guestTexts, nowTexts, signInTexts } from "./texts.ts";

const boot: Boot = { face: "client", lang: "en", names: { en: "Client portal", ru: "Портал клиента" }, company: "Northwind", logo: false };

const nobody = { state: "anonymous", email: "", organizations: [] };
const anna = { state: "guest", email: "anna@acme.example", organizations: [{ key: "acme", name: "Acme" }] };
const now = { organization: "Acme", guest: "Anna", contact: { name: "Vera Sales", title: "Account manager", email: "vera@seller.example" } };

interface Answer {
  status: number;
  body: unknown;
  headers?: Record<string, string>;
}

let root: Root;
let box: HTMLElement;
let answers: Record<string, Answer>;
let sent: { path: string; body: unknown }[];

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  window.localStorage.clear();
  window.sessionStorage.clear();
  window.history.replaceState(null, "", "/");
  answers = { "/api/session": { status: 200, body: nobody }, "/api/w/acme/now": { status: 200, body: now } };
  sent = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      if (init?.method === "POST") {
        const raw: unknown = init.body;
        sent.push({ path, body: typeof raw === "string" ? JSON.parse(raw) : undefined });
      }
      const a = answers[path];
      return a === undefined ? Promise.reject(new TypeError("no connection")) : Promise.resolve(new Response(JSON.stringify(a.body), { status: a.status, headers: a.headers ?? {} }));
    }),
  );
  box = document.createElement("div");
  document.body.replaceChildren(box);
  root = createRoot(box);
});

afterEach(() => {
  act(() => {
    root.unmount();
  });
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

async function settle(): Promise<void> {
  for (let i = 0; i < 12; i++) {
    await act(async () => {
      await Promise.resolve();
    });
  }
}

async function open(path: string, lang: Lang = "en"): Promise<void> {
  window.history.replaceState(null, "", path);
  act(() => {
    root.render(<App boot={{ ...boot, lang }} path={path} home={clientTexts} />);
  });
  await settle();
}

async function type(id: string, value: string): Promise<void> {
  const field = box.querySelector<HTMLInputElement>(`#${id}`);
  act(() => {
    // React notices a value that was set past its own property.
    if (field !== null) {
      Reflect.set(HTMLInputElement.prototype, "value", value, field);
    }
    field?.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await settle();
}

async function press(name: string): Promise<void> {
  const button = [...box.querySelectorAll("button")].find((b) => b.textContent === name);
  expect(button, `the button ${name}`).toBeDefined();
  act(() => {
    button?.click();
  });
  await settle();
}

const en = signInTexts.en;

async function askFor(email: string): Promise<void> {
  answers["/api/sign-in/code"] = { status: 202, body: { minutes: 10 } };
  await type("email", email);
  await press(en.ask);
}

describe("signing in", () => {
  it("takes the visitor from the address through the code to the screen of the organization", async () => {
    await open("/");
    await askFor(" anna@acme.example ");
    expect(sent).toEqual([{ path: "/api/sign-in/code", body: { email: "anna@acme.example", lang: "en" } }]);
    expect(box.textContent).toContain("If anna@acme.example was invited");
    expect(document.activeElement?.id).toBe("code");
    expect(box.querySelector("#code")?.getAttribute("autocomplete")).toBe("one-time-code");
    answers["/api/sign-in"] = { status: 200, body: anna };
    await type("code", "1234 5678");
    await press(en.enter);
    expect(sent[1]).toEqual({ path: "/api/sign-in", body: { code: "1234 5678" } });
    expect(window.location.pathname).toBe("/w/acme");
    expect(box.querySelector("h1")?.textContent).toBe("Now");
    expect(document.activeElement).toBe(box.querySelector("h1"));
    expect(box.textContent).toContain("Vera Sales, Account manager");
    expect(box.querySelector("a[href='mailto:vera@seller.example']")).not.toBeNull();
    expect(document.title).toBe("Now · Client portal");
  });

  it.each([
    ["wrongCode", 403, {}, en.wrongCode],
    ["noCode", 410, {}, en.noCode],
    ["badCode", 422, {}, en.badCode],
    ["tooOften", 429, { "Retry-After": "290" }, "Try again in 5 minutes."],
    ["unavailable", 503, {}, en.unavailable],
    ["internal", 500, {}, en.offline],
  ])("says what to do after %s and keeps the reader in the field", async (code, status, headers, words) => {
    await open("/");
    await askFor("anna@acme.example");
    answers["/api/sign-in"] = { status, body: { code }, headers };
    await type("code", "12345678");
    await press(en.enter);
    expect(box.querySelector("[role=alert]")?.textContent).toContain(words);
    expect(document.activeElement?.id).toBe("code");
    expect(box.querySelector("#code")?.getAttribute("aria-describedby")?.split(" ")).toHaveLength(2);
  });

  it("lets the guest enter the code they have when no new one is sent", async () => {
    await open("/");
    answers["/api/sign-in/code"] = { status: 429, body: { code: "tooOften" }, headers: { "Retry-After": "61" } };
    await type("email", "anna@acme.example");
    await press(en.ask);
    expect(box.querySelector("[role=alert]")?.textContent).toBe(en.tooManyCodes(2));
    await press(en.haveCode);
    expect(document.activeElement?.id).toBe("code");
    expect(box.querySelector("[role=alert]")?.textContent).toBe("");
    // The same on the next step, when the guest asks once more.
    await press(en.askAgain);
    expect(box.querySelector("[role=alert]")?.textContent).toContain("A code you already have works for 10 minutes");
    answers["/api/sign-in"] = { status: 200, body: anna };
    await type("code", "12345678");
    await press(en.enter);
    expect(box.querySelector("h1")?.textContent).toBe("Now");
  });

  it("sends a new code and goes back to another address", async () => {
    await open("/");
    await askFor("ana@acme.example");
    await press(en.askAgain);
    expect(sent).toHaveLength(2);
    expect(box.querySelector("[role=status]")?.textContent).toBe(en.sentAgain);
    await press(en.otherAddress);
    expect(box.querySelector<HTMLInputElement>("#email")?.value).toBe("ana@acme.example");
    expect(document.activeElement?.id).toBe("email");
  });

  it("remembers for ten minutes that a code was asked for", async () => {
    await open("/");
    await askFor("anna@acme.example");
    act(() => {
      root.unmount();
    });
    root = createRoot(box);
    await open("/");
    expect(box.querySelector("#code")).not.toBeNull();
    act(() => {
      root.unmount();
    });
    vi.useFakeTimers({ now: Date.now() + 10 * 60 * 1000, toFake: ["Date"] });
    root = createRoot(box);
    await open("/");
    expect(box.querySelector("#email")).not.toBeNull();
  });

  it("asks to sign in at the address of an organization, whether it is there or not", async () => {
    await open("/w/no-such-key");
    expect(box.querySelector("#email")).not.toBeNull();
    expect(box.textContent).not.toContain("not found");
  });
});

describe("a guest", () => {
  it("is told when the access was closed while the page was open", async () => {
    answers["/api/session"] = { status: 200, body: anna };
    await open("/w/acme");
    expect(box.textContent).toContain("Vera Sales");
    answers["/api/session"] = { status: 200, body: nobody };
    act(() => {
      document.dispatchEvent(new Event("visibilitychange"));
    });
    await settle();
    expect(box.querySelector("h1")?.textContent).toBe(guestTexts.en.endedTitle);
    expect(box.textContent).not.toContain("Vera Sales");
    expect(box.querySelector("#email")).not.toBeNull();
  });

  it("is told that the portal is out of date, and comes back by itself", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    answers["/api/session"] = { status: 200, body: { ...nobody, state: "unavailable" } };
    await open("/w/acme");
    expect(box.querySelector("h1")?.textContent).toBe(guestTexts.en.unavailableTitle);
    answers["/api/session"] = { status: 200, body: anna };
    act(() => {
      vi.advanceTimersByTime(60_000);
    });
    await settle();
    expect(box.querySelector("h1")?.textContent).toBe("Now");
  });

  it("does not find an organization of somebody else", async () => {
    answers["/api/session"] = { status: 200, body: anna };
    answers["/api/w/bridgewell/now"] = { status: 404, body: { code: "notFound" } };
    await open("/w/bridgewell");
    expect(box.querySelector("h1")?.textContent).toBe("Page not found");
  });

  it("chooses between two organizations and sees the other one", async () => {
    const both = { ...anna, organizations: [...anna.organizations, { key: "beta", name: "Beta" }] };
    answers["/api/session"] = { status: 200, body: both };
    await open("/");
    expect([...box.querySelectorAll("main a")].map((a) => a.getAttribute("href"))).toEqual(["/w/acme", "/w/beta"]);
    act(() => {
      root.unmount();
    });
    root = createRoot(box);
    await open("/w/acme");
    expect([...box.querySelectorAll("nav a")].map((a) => a.textContent)).toEqual(["Beta"]);
  });

  it("signs out", async () => {
    answers["/api/session"] = { status: 200, body: anna };
    answers["/api/sign-out"] = { status: 200, body: {} };
    await open("/w/acme");
    await press(guestTexts.en.signOut);
    expect(window.location.pathname).toBe("/");
    expect(box.querySelector("#email")).not.toBeNull();
    expect(box.textContent).not.toContain(guestTexts.en.endedTitle);
  });

  it("keeps the page and offers another try without a connection", async () => {
    answers["/api/session"] = { status: 200, body: anna };
    delete answers["/api/w/acme/now"];
    await open("/w/acme");
    expect(box.querySelector("h1")?.textContent).toBe(nowTexts.en.offlineTitle);
    answers["/api/w/acme/now"] = { status: 200, body: { ...now, contact: { name: "", title: "", email: "" } } };
    await press(nowTexts.en.again);
    expect(box.textContent).toContain(nowTexts.en.noContact);
  });
});

describe("the screens in both languages", () => {
  const session = (state: string): Answer => ({ status: 200, body: state === "guest" ? anna : { ...nobody, state } });
  it.each([
    ["en", "anonymous"],
    ["ru", "anonymous"],
    ["en", "guest"],
    ["ru", "guest"],
    ["en", "unavailable"],
    ["ru", "unavailable"],
  ] as const)("%s, %s: has no accessibility violations", async (lang, state) => {
    answers["/api/session"] = session(state);
    await open("/w/acme", lang);
    const result = await axe.run(document, { rules: { "color-contrast": { enabled: false } } });
    expect(result.violations).toEqual([]);
  });

  it.each([
    [1, "1 минуту"],
    [2, "2 минуты"],
    [5, "5 минут"],
    [11, "11 минут"],
    [21, "21 минуту"],
  ])("declines %i minutes in Russian", (n, words) => {
    expect(signInTexts.ru.tooOften(n)).toContain(words);
  });
});
