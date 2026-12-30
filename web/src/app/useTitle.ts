import { type RefObject, useEffect } from "react";
import { t } from "../i18n";

/** Puts the text of a heading into the title of the document while it is on the screen, so that a tab and a screen reader say which page this is. */
export function useTitle(heading: RefObject<HTMLElement | null>): void {
  useEffect(() => {
    const before = document.title;
    return () => {
      document.title = before;
    };
  }, []);
  // After each drawing, because the text of a heading can change.
  useEffect(() => {
    const page = heading.current?.textContent;
    if (page) {
      document.title = t("app.titleOf", { page });
    }
  });
}
