import type { KeyboardEvent } from "react";

const REACHED = "a[href], button, input, select, textarea, summary";
/** What is folded away cannot be reached. */
const FOLDED = "details:not([open]) > :not(summary) *";

/** Handles the Tab key in a dialog: the focus goes round in it and never leaves it. */
export function keepFocus(event: KeyboardEvent<HTMLElement>) {
  if (event.key !== "Tab") {
    return;
  }
  const box = event.currentTarget;
  const list = [...box.querySelectorAll<HTMLElement>(REACHED)].filter(
    (one) => !one.matches(":disabled") && !one.matches(FOLDED),
  );
  const { activeElement } = document;
  const step = event.shiftKey ? -1 : 1;
  let at = list.indexOf(activeElement as HTMLElement);
  if (at < 0) {
    // From a heading, on to what is next to it.
    const after = list.findIndex(
      (one) =>
        activeElement &&
        activeElement !== box &&
        activeElement.compareDocumentPosition(one) & Node.DOCUMENT_POSITION_FOLLOWING,
    );
    at = after < 0 ? (event.shiftKey ? 0 : -1) : event.shiftKey ? after : after - 1;
  }
  event.preventDefault();
  list[(at + step + list.length) % list.length]?.focus();
}
