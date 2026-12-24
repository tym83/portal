import axe from "axe-core";
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { clientTexts } from "../client/texts.ts";
import { partnerTexts } from "../partner/texts.ts";
import { App } from "./App.tsx";
import { languages, readBoot, type Boot } from "./boot.ts";
import { common } from "./texts.ts";

const boot: Boot = {
  face: "client",
  lang: "ru",
  names: { en: "Client portal", ru: "Портал клиента" },
  company: "Northwind",
  logo: false,
};

let root: Root;
let box: HTMLElement;

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  window.localStorage.clear();
  box = document.createElement("div");
  document.body.replaceChildren(box);
  root = createRoot(box);
});

afterEach(() => {
  act(() => {
    root.unmount();
  });
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

function show(b: Boot, path = "/", home = clientTexts): void {
  act(() => {
    root.render(<App boot={b} path={path} home={home} />);
  });
}

function pressLanguage(): void {
  act(() => {
    box.querySelector("button")?.click();
  });
}

describe("the first page", () => {
  it("names the portal and the company in the language of the page", () => {
    show(boot);
    expect(box.querySelector("h1")?.textContent).toBe("Портал клиента");
    expect(box.textContent).toContain("клиентов компании Northwind");
    expect(document.title).toBe("Портал клиента");
    expect(document.documentElement.lang).toBe("ru");
  });

  it("reads well without a company", () => {
    show({ ...boot, company: "", lang: "en" });
    expect(box.textContent).toContain("the clients of our company.");
  });

  it("changes the language and remembers it", () => {
    show(boot);
    pressLanguage();
    expect(document.title).toBe("Client portal");
    expect(document.documentElement.lang).toBe("en");
    act(() => {
      root.unmount();
    });
    root = createRoot(box);
    show(boot);
    expect(box.querySelector("h1")?.textContent).toBe("Client portal");
  });

  it("changes the language when the browser keeps nothing", () => {
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw new DOMException("denied", "SecurityError");
    });
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new DOMException("denied", "SecurityError");
    });
    show(boot);
    pressLanguage();
    expect(box.querySelector("h1")?.textContent).toBe("Client portal");
  });

  it("shows the logo of each theme with the company as its text", () => {
    show({ ...boot, logo: true });
    expect(box.querySelector("img")?.getAttribute("alt")).toBe("Northwind");
    expect(box.querySelector("source")?.getAttribute("srcset")).toBe("/brand/logo/dark");
  });
});

describe("an unknown address", () => {
  it("says so and leads to the first page", () => {
    show(boot, "/w/acme/documents");
    expect(box.querySelector("h1")?.textContent).toBe("Страница не найдена");
    expect(box.querySelector("a")?.getAttribute("href")).toBe("/");
    expect(document.title).toBe("Страница не найдена · Портал клиента");
  });
});

describe("both faces in both languages", () => {
  const faces = { client: clientTexts, partner: partnerTexts };
  const cases = languages.flatMap((lang) => (["client", "partner"] as const).map((face) => ({ lang, face })));

  it.each(cases)("$face in $lang has no accessibility violations", async ({ lang, face }) => {
    show({ ...boot, face, lang }, "/", faces[face]);
    // jsdom draws nothing, so the contrast is checked in the browser.
    const result = await axe.run(document, { rules: { "color-contrast": { enabled: false } } });
    expect(result.violations).toEqual([]);
  });

  it("the languages say the same number of things", () => {
    expect(common.en.access).toHaveLength(common.ru.access.length);
    expect(clientTexts.en.inside).toHaveLength(clientTexts.ru.inside.length);
    expect(partnerTexts.en.inside).toHaveLength(partnerTexts.ru.inside.length);
  });
});

describe("readBoot", () => {
  it("reads what the server wrote", () => {
    box.innerHTML = `<script type="application/json" id="boot">${JSON.stringify(boot)}</script>`;
    expect(readBoot(document)).toEqual(boot);
  });

  it.each([["nothing", ""], ["another shape", `<script id="boot" type="application/json">{"face":"staff"}</script>`]])(
    "refuses %s",
    (_, html) => {
      box.innerHTML = html;
      expect(() => readBoot(document)).toThrow("not filled in");
    },
  );
});
