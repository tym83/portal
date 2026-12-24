import { StrictMode } from "react";
import { createRoot } from "react-dom/client";

import { App } from "./App.tsx";
import { readBoot, type Lang } from "./boot.ts";
import type { HomeTexts } from "./texts.ts";
import "./style.css";

/** start shows a face in the page the server filled in. */
export function start(home: Record<Lang, HomeTexts>): void {
  const root = document.getElementById("root");
  if (root === null) {
    throw new Error("the page has no root element");
  }
  createRoot(root).render(
    <StrictMode>
      <App boot={readBoot(document)} path={window.location.pathname} home={home} />
    </StrictMode>,
  );
}
