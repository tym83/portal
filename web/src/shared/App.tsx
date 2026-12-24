import { useCallback, useEffect, useRef, useState, type ReactElement, type RefObject } from "react";

import { api, type Session } from "./api.ts";
import { savedLang, saveLang, type Boot, type Lang } from "./boot.ts";
import { NowScreen, Organizations } from "./NowScreen.tsx";
import { SignIn } from "./SignIn.tsx";
import { common, guestTexts, nowTexts, type HomeTexts } from "./texts.ts";

interface Props {
  boot: Boot;
  /** The address the visitor opened. */
  path: string;
  home: Record<Lang, HomeTexts>;
}

/** How often an open page asks whether its guest is still let in. */
const lookEvery = 60_000;

const workspace = /^\/w\/([a-z0-9-]+)$/;

/** Which screen is shown; it follows from the address and the session. */
type Screen = "home" | "sign-in" | "choose" | "now" | "ended" | "unavailable" | "not-found" | "opening";

function screenOf(path: string, organization: string | undefined, session: Session | null, ended: boolean, missing: boolean): Screen {
  if ((path !== "/" && organization === undefined) || missing) {
    return "not-found";
  }
  if (session?.state === "unavailable") {
    return "unavailable";
  }
  if (session?.state === "guest") {
    return organization === undefined ? "choose" : "now";
  }
  if (ended) {
    return "ended";
  }
  if (organization === undefined) {
    return "home";
  }
  return session === null ? "opening" : "sign-in";
}

export function App({ boot, path, home }: Props): ReactElement {
  const [lang, setLang] = useState(() => savedLang(boot.lang));
  const [session, setSession] = useState<Session | null>(null);
  // Set when a guest was here before the session was gone.
  const [ended, setEnded] = useState(false);
  const [missing, setMissing] = useState(false);
  const [at, setAt] = useState(path);
  const title = useRef<HTMLHeadingElement>(null);
  const organization = workspace.exec(at)?.[1];
  const screen = screenOf(at, organization, session, ended, missing);
  const t = common[lang];
  const name = boot.names[lang];

  const meet = useCallback((s: Session) => {
    setSession((before) => {
      setEnded((was) => (s.state === "anonymous" ? was || before?.state === "guest" : false));
      return s;
    });
    // One organization is no choice.
    const only = s.organizations.length === 1 ? s.organizations[0] : undefined;
    if (only !== undefined && window.location.pathname === "/") {
      window.history.replaceState(null, "", `/w/${only.key}`);
      setAt(`/w/${only.key}`);
    }
  }, []);

  const look = useCallback(() => {
    api.session().then(meet, () => {
      // Without an answer the page stays as it is and asks again.
    });
  }, [meet]);

  // An open page learns within a minute, and at once when its reader comes
  // back to it, that the access was closed or the portal went away.
  useEffect(() => {
    look();
    const timer = window.setInterval(look, lookEvery);
    const back = (): void => {
      if (document.visibilityState === "visible") {
        look();
      }
    };
    document.addEventListener("visibilitychange", back);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", back);
    };
  }, [look]);

  const heading: Partial<Record<Screen, string>> = {
    "not-found": t.notFoundTitle,
    now: nowTexts[lang].title,
    choose: guestTexts[lang].chooseTitle,
    ended: guestTexts[lang].endedTitle,
    unavailable: guestTexts[lang].unavailableTitle,
  };
  const head = heading[screen];
  useEffect(() => {
    document.documentElement.lang = lang;
    document.title = head === undefined ? name : `${head} · ${name}`;
  }, [lang, name, head]);

  // A screen that replaced another one takes the focus to its heading, so
  // that a screen reader says what happened.
  const shown = useRef(screen);
  useEffect(() => {
    if (shown.current !== screen && screen !== "home" && shown.current !== "opening") {
      title.current?.focus();
    }
    shown.current = screen;
  }, [screen]);

  const refused = useCallback(
    (code: string) => {
      if (code === "notFound") {
        setMissing(true);
      } else {
        look();
      }
    },
    [look],
  );

  async function signOut(): Promise<void> {
    try {
      await api.signOut();
    } catch {
      look();
      return;
    }
    setEnded(false);
    setMissing(false);
    setSession({ state: "anonymous", email: "", organizations: [] });
    window.history.replaceState(null, "", "/");
    setAt("/");
  }

  return (
    <>
      <Header
        boot={boot}
        lang={lang}
        email={session?.state === "guest" ? session.email : null}
        onLang={(next) => {
          saveLang(next);
          setLang(next);
        }}
        onSignOut={() => void signOut()}
      />
      <main>
        <Body screen={screen} boot={boot} lang={lang} home={home} session={session} organization={organization ?? ""} title={title} onSession={meet} onRefusal={refused} />
      </main>
    </>
  );
}

interface HeaderProps {
  boot: Boot;
  lang: Lang;
  /** The address of the signed-in guest, null for anybody else. */
  email: string | null;
  onLang: (lang: Lang) => void;
  onSignOut: () => void;
}

function Header({ boot, lang, email, onLang, onSignOut }: HeaderProps): ReactElement {
  const other = lang === "en" ? "ru" : "en";
  return (
    <header className="top">
      <Mark boot={boot} />
      <div className="tools">
        <button
          type="button"
          className="lang"
          lang={other}
          onClick={() => {
            onLang(other);
          }}
        >
          {common[lang].otherLanguage}
        </button>
        {email !== null && (
          <button type="button" className="lang" title={email} onClick={onSignOut}>
            {guestTexts[lang].signOut}
          </button>
        )}
      </div>
    </header>
  );
}

interface BodyProps {
  screen: Screen;
  boot: Boot;
  lang: Lang;
  home: Record<Lang, HomeTexts>;
  session: Session | null;
  organization: string;
  title: RefObject<HTMLHeadingElement | null>;
  onSession: (s: Session) => void;
  onRefusal: (code: string) => void;
}

function Body({ screen, boot, lang, home, session, organization, title, onSession, onRefusal }: BodyProps): ReactElement {
  const t = guestTexts[lang];
  const signIn = <SignIn lang={lang} onSession={onSession} />;
  switch (screen) {
    case "home":
      return <Home name={boot.names[lang]} company={boot.company} lang={lang} texts={home[lang]} signIn={session === null ? null : signIn} />;
    case "sign-in":
      return (
        <>
          <h1>{boot.names[lang]}</h1>
          {signIn}
        </>
      );
    case "ended":
      return (
        <Message refer={title} title={t.endedTitle} text={t.ended}>
          {signIn}
        </Message>
      );
    case "unavailable":
      return <Message refer={title} title={t.unavailableTitle} text={t.unavailable} />;
    case "choose":
      return (
        <Message refer={title} title={t.chooseTitle} text={t.choose}>
          <Organizations list={session?.organizations ?? []} />
        </Message>
      );
    case "now":
      return <NowScreen key={organization} lang={lang} organization={organization} all={session?.organizations ?? []} title={title} onRefusal={onRefusal} />;
    case "opening":
      return (
        <p role="status" className="hint">
          {nowTexts[lang].loading}
        </p>
      );
    case "not-found":
      return (
        <Message refer={title} title={common[lang].notFoundTitle} text={common[lang].notFound}>
          <p>
            <a href="/">{common[lang].toHome}</a>
          </p>
        </Message>
      );
  }
}

interface MessageProps {
  refer: RefObject<HTMLHeadingElement | null>;
  title: string;
  text: string;
  children?: ReactElement;
}

function Message({ refer, title, text, children }: MessageProps): ReactElement {
  return (
    <>
      <h1 ref={refer} tabIndex={-1}>
        {title}
      </h1>
      <p className="lead">{text}</p>
      {children}
    </>
  );
}

/** The installation's logo, else its company's name. */
function Mark({ boot }: { boot: Boot }): ReactElement {
  if (!boot.logo) {
    return <p className="company">{boot.company}</p>;
  }
  return (
    <picture>
      <source srcSet="/brand/logo/dark" media="(prefers-color-scheme: dark)" />
      <img className="logo" src="/brand/logo/light" alt={boot.company} />
    </picture>
  );
}

interface HomeProps {
  name: string;
  company: string;
  lang: Lang;
  texts: HomeTexts;
  signIn: ReactElement | null;
}

function Home({ name, company, lang, texts, signIn }: HomeProps): ReactElement {
  const t = common[lang];
  return (
    <>
      <h1>{name}</h1>
      <p className="lead">{texts.lead(company)}</p>
      {signIn}
      <section className="access">
        <h2>{t.accessTitle}</h2>
        {t.access.map((p) => (
          <p key={p}>{p}</p>
        ))}
      </section>
      <section>
        <h2>{t.insideTitle}</h2>
        <dl>
          {texts.inside.map((x) => (
            <div key={x.title}>
              <dt>{x.title}</dt>
              <dd>{x.text}</dd>
            </div>
          ))}
        </dl>
      </section>
    </>
  );
}
