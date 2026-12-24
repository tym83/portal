import { useEffect, useState, type ReactElement, type RefObject } from "react";

import { api, Refusal, type Now, type Organization } from "./api.ts";
import type { Lang } from "./boot.ts";
import { nowTexts } from "./texts.ts";

interface Props {
  lang: Lang;
  organization: string;
  /** The guest's organizations; a choice is offered when there are more. */
  all: Organization[];
  title: RefObject<HTMLHeadingElement | null>;
  /** Tells that the portal refused: the session ended, the organization is
   *  not the guest's, or the portal lets nobody in now. */
  onRefusal: (code: string) => void;
}

/** The first screen of an organization: what is needed from the guest, what
 *  is new and who answers here. */
export function NowScreen({ lang, organization, all, title, onRefusal }: Props): ReactElement {
  const t = nowTexts[lang];
  const [now, setNow] = useState<Now | null>(null);
  const [offline, setOffline] = useState(false);
  const [round, setRound] = useState(0);

  useEffect(() => {
    let live = true;
    api
      .now(organization)
      .then((x) => {
        if (live) {
          setNow(x);
          setOffline(false);
        }
      })
      .catch((e: unknown) => {
        if (!live) {
          return;
        }
        const code = e instanceof Refusal ? e.code : "";
        if (code === "signedOut" || code === "notFound" || code === "unavailable") {
          onRefusal(code);
        } else {
          setOffline(true);
        }
      });
    return () => {
      live = false;
    };
  }, [organization, round, onRefusal]);

  // The heading comes with the answer, after the screen before it took the
  // focus away with its form.
  const here = now !== null || offline;
  useEffect(() => {
    if (here && document.activeElement === document.body) {
      title.current?.focus();
    }
  }, [here, title]);

  if (now === null) {
    return offline ? (
      <>
        <h1 ref={title} tabIndex={-1}>
          {t.offlineTitle}
        </h1>
        <p className="lead">{t.offline}</p>
        <button
          type="button"
          className="main"
          onClick={() => {
            setRound(round + 1);
          }}
        >
          {t.again}
        </button>
      </>
    ) : (
      <p role="status" className="hint">
        {t.loading}
      </p>
    );
  }
  const others = all.filter((o) => o.key !== organization);
  const c = now.contact;
  return (
    <>
      <p className="eyebrow">{now.organization}</p>
      <h1 ref={title} tabIndex={-1}>
        {t.title}
      </h1>
      <section className="block">
        <h2>{t.neededTitle}</h2>
        <p>{t.needed}</p>
      </section>
      <section className="block">
        <h2>{t.newTitle}</h2>
        <p>{t.news}</p>
      </section>
      <section className="block">
        <h2>{t.contactTitle}</h2>
        {c.name === "" ? (
          <p>{t.noContact}</p>
        ) : (
          <div>
            <p>
              <strong>{c.name}</strong>
              {c.title === "" ? "" : `, ${c.title}`}
            </p>
            {c.email !== "" && (
              <p>
                <a href={`mailto:${c.email}`}>{c.email}</a>
              </p>
            )}
            <p className="hint">{t.contact}</p>
          </div>
        )}
      </section>
      {others.length > 0 && (
        <nav className="block" aria-labelledby="others">
          <h2 id="others">{t.othersTitle}</h2>
          <Organizations list={others} />
        </nav>
      )}
    </>
  );
}

export function Organizations({ list }: { list: Organization[] }): ReactElement {
  return (
    <ul className="organizations">
      {list.map((o) => (
        <li key={o.key}>
          <a href={`/w/${o.key}`}>{o.name}</a>
        </li>
      ))}
    </ul>
  );
}
