import type { MouseEvent, ReactNode } from "react";
import { navigate } from "./usePath";

/** A link to another page of the game. */
export function Link({ to, children }: { to: string; children: ReactNode }) {
  function open(event: MouseEvent) {
    // Leave "open in a new tab" and similar to the browser.
    if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) {
      return;
    }
    event.preventDefault();
    navigate(to);
  }
  return (
    <a href={to} onClick={open}>
      {children}
    </a>
  );
}
