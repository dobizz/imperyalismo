import { useCallback, useEffect, useRef, useState } from "react";
import type { MatchStore } from "../../net/matchStore";
import { type Control, type Move, nextMove } from "./steps";

/** Marks the control that is next. The style sheet puts a frame around it. */
const MARK = "data-guide-target";
/**
 * How often the guide looks at the controls, in milliseconds. What is typed or chosen in them changes no element, so there is
 * no single event for it.
 */
const PAUSE = 150;

const element = (target: string) =>
  document.querySelector<HTMLElement>(`[data-guide="${CSS.escape(target)}"]`);

function read(target: string): Control | undefined {
  const found = element(target);
  if (!found) {
    return undefined;
  }
  const { value = "", checked = false } = found as Partial<HTMLInputElement>;
  const on =
    checked ||
    ["aria-expanded", "aria-pressed"].some((name) => found.getAttribute(name) === "true");
  return { value, on, typing: document.activeElement === found };
}

/**
 * Follows what the player does on the screen, and marks the control that is next. Returns the number of that move, and a
 * function that takes the player there: it opens the panel and the page and puts the focus on the control.
 */
export function useTarget(store: MatchStore, moves: readonly Move[]) {
  const latest = useRef(moves);
  latest.current = moves;
  const [at, setAt] = useState(() => nextMove(moves, read));
  const seen = useRef(at);
  const leading = useRef(false);
  /** The tick of the first view that surely shows the last order. */
  const shown = useRef(0);

  useEffect(() => {
    let marked: HTMLElement | null = null;
    let scrolls = 0;
    const mark = (next: HTMLElement | null) => {
      if (next !== marked) {
        marked?.removeAttribute(MARK);
        next?.setAttribute(MARK, "");
        marked = next;
        scrolls = 3;
      }
      // Again a moment later, when the new words have changed the height of the guide and so of the panel.
      if (scrolls > 0) {
        scrolls--;
        marked?.scrollIntoView?.({ block: "nearest" });
      }
    };
    const look = () => {
      // A form is empty again before the view shows its order. That is not the time to explain it all once more.
      const { pending, view } = store.getState();
      const tick = view?.tick ?? 0;
      if (pending.length > 0) {
        shown.current = tick + 2;
      }
      if (tick < shown.current) {
        return;
      }
      const now = nextMove(latest.current, read);
      const settled = now === seen.current;
      seen.current = now;
      if (!settled) {
        return;
      }
      setAt(now);
      const move = latest.current[now];
      const target = move ? element(move.target) : null;
      mark(target);
      if (!leading.current || !move) {
        return;
      }
      if (move.kind === "panel" || move.kind === "page") {
        target?.click();
      } else {
        target?.focus();
        leading.current = false;
      }
    };
    look();
    const timer = window.setInterval(look, PAUSE);
    return () => {
      window.clearInterval(timer);
      mark(null);
    };
  }, [store]);

  const lead = useCallback(() => {
    leading.current = true;
  }, []);
  return { at, lead };
}
