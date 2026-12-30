import type { MouseEvent, ReactNode } from "react";
import { navigate } from "./usePath";

interface Props {
  to: string;
  className?: string;
  /** What screen readers say, if the text alone is not clear. It must contain the text. */
  label?: string;
  /** What opens the address, if it is not simply the next page. */
  open?: (to: string, from: HTMLElement) => void;
  children: ReactNode;
}

/** A link to another page of the game. */
export function Link({ to, className, label, open = navigate, children }: Props) {
  function follow(event: MouseEvent<HTMLElement>) {
    // Leave "open in a new tab" and similar to the browser.
    if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) {
      return;
    }
    event.preventDefault();
    open(to, event.currentTarget);
  }
  return (
    <a href={to} className={className} aria-label={label} onClick={follow}>
      {children}
    </a>
  );
}
