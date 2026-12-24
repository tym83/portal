// What the server writes into the page (internal/public/page.go).

export const languages = ["en", "ru"] as const;
export type Lang = (typeof languages)[number];

export interface Boot {
  face: "client" | "partner";
  lang: Lang;
  names: Record<Lang, string>;
  /** The installation's company, "" when it is not named. */
  company: string;
  logo: boolean;
}

function isLang(v: unknown): v is Lang {
  return v === "en" || v === "ru";
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null;
}

function isBoot(v: unknown): v is Boot {
  return (
    isRecord(v) &&
    (v["face"] === "client" || v["face"] === "partner") &&
    isLang(v["lang"]) &&
    isRecord(v["names"]) &&
    typeof v["names"]["en"] === "string" &&
    typeof v["names"]["ru"] === "string" &&
    typeof v["company"] === "string" &&
    typeof v["logo"] === "boolean"
  );
}

export function readBoot(page: Document): Boot {
  const data: unknown = JSON.parse(page.getElementById("boot")?.textContent ?? "null");
  if (!isBoot(data)) {
    throw new Error("the page was not filled in by the server");
  }
  return data;
}

const langKey = "portal.lang";

/** The language the visitor chose before, else the one of the page. */
export function savedLang(page: Lang): Lang {
  try {
    const v = window.localStorage.getItem(langKey);
    return isLang(v) ? v : page;
  } catch {
    return page; // the browser keeps nothing for this site
  }
}

export function saveLang(lang: Lang): void {
  try {
    window.localStorage.setItem(langKey, lang);
  } catch {
    // The choice then lasts until the page is closed.
  }
}
