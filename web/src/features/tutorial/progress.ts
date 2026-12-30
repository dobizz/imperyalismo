import { type RefObject, useCallback, useRef, useState } from "react";
import { STEPS, type StepId } from "./steps";

const KEY = "imperyalismo.tutorial";
const OFFER_KEY = "imperyalismo.tutorial.offer";

interface Saved {
  readonly done: ReadonlySet<StepId>;
  readonly hidden: boolean;
}

/** How far the player is in the tutorial of one match. */
export interface Progress extends Saved {
  readonly finish: (steps: readonly StepId[]) => void;
  readonly hide: (hidden: boolean) => void;
  /** The button in the match bar that shows the guide. It gets the focus when the guide goes. */
  readonly button: RefObject<HTMLButtonElement | null>;
}

/**
 * Remembers the steps that are done, in this browser. There is no more to lose than hints: what the view still shows counts
 * again, and the rest can be skipped.
 */
export function useProgress(match: string): Progress {
  const [saved, setSaved] = useState(() => read(match));
  const button = useRef<HTMLButtonElement>(null);
  const change = useCallback(
    (next: (old: Saved) => Saved) =>
      setSaved((old) => {
        const now = next(old);
        write(KEY, JSON.stringify({ match, done: [...now.done], hidden: now.hidden }));
        return now;
      }),
    [match],
  );
  const finish = useCallback(
    (steps: readonly StepId[]) =>
      change((old) => ({ ...old, done: new Set([...old.done, ...steps]) })),
    [change],
  );
  const hide = useCallback((hidden: boolean) => change((old) => ({ ...old, hidden })), [change]);
  return { ...saved, finish, hide, button };
}

function read(match: string): Saved {
  try {
    const saved = JSON.parse(window.localStorage.getItem(KEY) ?? "null");
    if (saved?.match === match && Array.isArray(saved.done)) {
      return {
        done: new Set(STEPS.filter((step) => saved.done.includes(step))),
        hidden: saved.hidden === true,
      };
    }
  } catch {
    // The browser refuses storage, or something else wrote there.
  }
  return { done: new Set(), hidden: false };
}

function write(key: string, value: string) {
  try {
    window.localStorage.setItem(key, value);
  } catch {
    // The browser refuses storage, so it lasts until the page closes.
  }
}

/** Whether the lobby still offers the tutorial to a new player. */
export function isOffered(): boolean {
  try {
    return window.localStorage.getItem(OFFER_KEY) === null;
  } catch {
    return true;
  }
}

export const stopOffering = () => write(OFFER_KEY, "no");
