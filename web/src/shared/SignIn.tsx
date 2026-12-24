import { useEffect, useId, useRef, useState, type ReactElement, type SyntheticEvent } from "react";

import { api, Refusal, type Session } from "./api.ts";
import type { Lang } from "./boot.ts";
import { signInTexts, type SignInTexts } from "./texts.ts";

/** A code lives for ten minutes, and so does the memory of having asked:
 *  a phone may drop the page while its owner reads the letter. */
const codeLife = 10 * 60 * 1000;
const askedKey = "portal.asked";

function readAsked(): string {
  try {
    const [at = "", email = ""] = (window.sessionStorage.getItem(askedKey) ?? "").split(" ");
    return Date.now() - Number(at) < codeLife ? email : "";
  } catch {
    return ""; // the browser keeps nothing for this site
  }
}

function saveAsked(email: string): void {
  try {
    if (email === "") {
      window.sessionStorage.removeItem(askedKey);
    } else {
      window.sessionStorage.setItem(askedKey, `${String(Date.now())} ${email}`);
    }
  } catch {
    // The visitor then starts again after a reload.
  }
}

/** What the last try ended with, kept apart from its words so that they
 *  follow the language. */
interface Trouble {
  code: string;
  /** Whether it was a request for a code. */
  asking: boolean;
  minutes: number;
}

function words(t: SignInTexts, trouble: Trouble): string {
  switch (trouble.code) {
    case "badAddress":
      return t.badAddress;
    case "badCode":
      return t.badCode;
    case "wrongCode":
      return t.wrongCode;
    case "noCode":
      return t.noCode;
    case "tooOften":
      return (trouble.asking ? t.tooManyCodes : t.tooOften)(Math.max(1, trouble.minutes));
    case "unavailable":
      return t.unavailable;
    default:
      return t.offline;
  }
}

interface Props {
  lang: Lang;
  onSession: (s: Session) => void;
}

export function SignIn({ lang, onSession }: Props): ReactElement {
  const t = signInTexts[lang];
  const [email, setEmail] = useState(readAsked);
  const [asked, setAsked] = useState(email !== "");
  const [code, setCode] = useState("");
  const [trouble, setTrouble] = useState<Trouble | null>(null);
  const [again, setAgain] = useState(false);
  const [busy, setBusy] = useState(false);
  const field = useRef<HTMLInputElement>(null);
  const moved = useRef(false);
  const titleId = useId();
  const hintId = useId();
  const troubleId = useId();

  // The next field takes the focus after a step, never at the first sight
  // of the page.
  useEffect(() => {
    if (moved.current) {
      field.current?.focus();
    }
    moved.current = true;
  }, [asked]);

  async function attempt(asking: boolean, work: () => Promise<void>): Promise<void> {
    if (busy) {
      return;
    }
    setBusy(true);
    setTrouble(null);
    setAgain(false);
    try {
      await work();
    } catch (e) {
      setTrouble(e instanceof Refusal ? { code: e.code, asking, minutes: e.minutes } : { code: "", asking, minutes: 0 });
      field.current?.focus();
      field.current?.select();
    }
    setBusy(false);
  }

  async function ask(): Promise<void> {
    await attempt(true, async () => {
      await api.askCode(email.trim(), lang);
      saveAsked(email.trim());
      setAgain(asked);
      setAsked(true);
      setCode("");
    });
  }

  async function enter(): Promise<void> {
    await attempt(false, async () => {
      const s = await api.signIn(code);
      saveAsked("");
      onSession(s);
    });
  }

  function send(e: SyntheticEvent, work: () => Promise<void>): void {
    e.preventDefault();
    void work();
  }

  const note = (
    <div role="alert" id={troubleId} className="trouble">
      {trouble !== null && <p>{words(t, trouble)}</p>}
    </div>
  );
  const described = trouble === null ? hintId : `${hintId} ${troubleId}`;

  if (!asked) {
    return (
      <section className="sign-in" aria-labelledby={titleId}>
        <h2 id={titleId}>{t.title}</h2>
        <form
          noValidate
          onSubmit={(e) => {
            send(e, ask);
          }}
        >
          <label htmlFor="email">{t.email}</label>
          <p id={hintId} className="hint">
            {t.emailHint}
          </p>
          <input
            ref={field}
            id="email"
            name="email"
            type="email"
            inputMode="email"
            autoComplete="email"
            autoCapitalize="none"
            spellCheck={false}
            maxLength={254}
            value={email}
            aria-describedby={described}
            aria-invalid={trouble?.code === "badAddress"}
            onChange={(e) => {
              setEmail(e.target.value);
            }}
          />
          {note}
          <button type="submit" className="main" aria-disabled={busy}>
            {busy ? t.asking : t.ask}
          </button>
          {trouble?.code === "tooOften" && (
            <p className="other">
              <button
                type="button"
                className="plain"
                onClick={() => {
                  setTrouble(null);
                  setAsked(true);
                }}
              >
                {t.haveCode}
              </button>
            </p>
          )}
        </form>
      </section>
    );
  }
  return (
    <section className="sign-in" aria-labelledby={titleId}>
      <h2 id={titleId}>{t.codeTitle}</h2>
      <form
        noValidate
        onSubmit={(e) => {
          send(e, enter);
        }}
      >
        <p id={hintId}>{t.sent(email)}</p>
        <label htmlFor="code">{t.code}</label>
        <input
          ref={field}
          id="code"
          name="code"
          className="code"
          type="text"
          inputMode="numeric"
          autoComplete="one-time-code"
          maxLength={12}
          value={code}
          aria-describedby={described}
          aria-invalid={trouble?.code === "wrongCode" || trouble?.code === "badCode"}
          onChange={(e) => {
            setCode(e.target.value);
          }}
        />
        {note}
        <p role="status" className="hint">
          {again ? t.sentAgain : ""}
        </p>
        <button type="submit" className="main" aria-disabled={busy}>
          {busy ? t.entering : t.enter}
        </button>
        <p className="other">
          <button type="button" className="plain" aria-disabled={busy} onClick={() => void ask()}>
            {t.askAgain}
          </button>
          <button
            type="button"
            className="plain"
            onClick={() => {
              saveAsked("");
              setTrouble(null);
              setAsked(false);
            }}
          >
            {t.otherAddress}
          </button>
        </p>
      </form>
    </section>
  );
}
