import { useEffect, useState, type ReactElement } from "react";

import { savedLang, saveLang, type Boot, type Lang } from "./boot.ts";
import { common, type HomeTexts } from "./texts.ts";

interface Props {
  boot: Boot;
  /** The address the visitor opened. */
  path: string;
  home: Record<Lang, HomeTexts>;
}

export function App({ boot, path, home }: Props): ReactElement {
  const [lang, setLang] = useState(() => savedLang(boot.lang));
  const known = path === "/";
  const t = common[lang];
  const name = boot.names[lang];

  useEffect(() => {
    document.documentElement.lang = lang;
    document.title = known ? name : `${t.notFoundTitle} · ${name}`;
  }, [lang, known, name, t]);

  const other = lang === "en" ? "ru" : "en";
  return (
    <>
      <header className="top">
        <Mark boot={boot} />
        <button
          type="button"
          className="lang"
          lang={other}
          onClick={() => {
            saveLang(other);
            setLang(other);
          }}
        >
          {t.otherLanguage}
        </button>
      </header>
      <main>{known ? <Home name={name} company={boot.company} lang={lang} texts={home[lang]} /> : <NotFound lang={lang} />}</main>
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

function Home({ name, company, lang, texts }: { name: string; company: string; lang: Lang; texts: HomeTexts }): ReactElement {
  const t = common[lang];
  return (
    <>
      <h1>{name}</h1>
      <p className="lead">{texts.lead(company)}</p>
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

function NotFound({ lang }: { lang: Lang }): ReactElement {
  const t = common[lang];
  return (
    <>
      <h1>{t.notFoundTitle}</h1>
      <p className="lead">{t.notFound}</p>
      <p>
        <a href="/">{t.toHome}</a>
      </p>
    </>
  );
}
