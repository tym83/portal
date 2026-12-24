// The portal's own API. The session is in a cookie the page cannot read,
// so the page asks who is looking at it.

export interface Organization {
  key: string;
  name: string;
}

export interface Session {
  state: "anonymous" | "guest" | "unavailable";
  email: string;
  organizations: Organization[];
}

export interface Now {
  organization: string;
  guest: string;
  contact: { name: string; title: string; email: string };
}

/** Refusal is an answer of the portal that is not a success; code "" is an
 *  answer that never came. */
export class Refusal extends Error {
  readonly code: string;
  /** Minutes to wait before the next try, 0 when it is not about that. */
  readonly minutes: number;

  constructor(code: string, minutes = 0) {
    super(code === "" ? "no answer" : code);
    this.name = "Refusal";
    this.code = code;
    this.minutes = minutes;
  }
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

function text(v: unknown): string {
  if (typeof v !== "string") {
    throw new Refusal("");
  }
  return v;
}

async function call(method: "GET" | "POST", path: string, body?: Record<string, string>): Promise<Record<string, unknown>> {
  let answer: Response;
  let data: unknown;
  try {
    answer = await fetch(path, {
      method,
      credentials: "same-origin",
      headers: { Accept: "application/json", ...(body === undefined ? {} : { "Content-Type": "application/json" }) },
      ...(body === undefined ? {} : { body: JSON.stringify(body) }),
    });
    data = await answer.json();
  } catch {
    throw new Refusal("");
  }
  if (!isRecord(data)) {
    throw new Refusal("");
  }
  if (!answer.ok) {
    const seconds = Number(answer.headers.get("Retry-After") ?? 0);
    throw new Refusal(typeof data["code"] === "string" ? data["code"] : "", Math.ceil(seconds / 60));
  }
  return data;
}

function readSession(d: Record<string, unknown>): Session {
  const state = d["state"];
  if (state !== "anonymous" && state !== "guest" && state !== "unavailable") {
    throw new Refusal("");
  }
  const list: unknown[] = Array.isArray(d["organizations"]) ? d["organizations"] : [];
  return {
    state,
    email: text(d["email"]),
    organizations: list.filter(isRecord).map((o) => ({ key: text(o["key"]), name: text(o["name"]) })),
  };
}

export const api = {
  session: async (): Promise<Session> => readSession(await call("GET", "/api/session")),

  /** askCode asks for a letter with a code. The answer is the same whether
   *  the address was invited or not. */
  askCode: async (email: string, lang: string): Promise<void> => {
    await call("POST", "/api/sign-in/code", { email, lang });
  },

  signIn: async (code: string): Promise<Session> => readSession(await call("POST", "/api/sign-in", { code })),

  signOut: async (): Promise<void> => {
    await call("POST", "/api/sign-out", {});
  },

  now: async (organization: string): Promise<Now> => {
    const d = await call("GET", `/api/w/${encodeURIComponent(organization)}/now`);
    const c = isRecord(d["contact"]) ? d["contact"] : {};
    return {
      organization: text(d["organization"]),
      guest: text(d["guest"]),
      contact: { name: text(c["name"]), title: text(c["title"]), email: text(c["email"]) },
    };
  },
};
