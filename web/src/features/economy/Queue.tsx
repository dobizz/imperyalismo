import { type ReactNode, useEffect, useRef } from "react";
import type { WaitReason } from "../../net/gen/imperyalismo/v1/server_pb";
import { isStuck } from "./words";

/** The heading and the list of a queue. */
export function Queue({
  title,
  intro,
  empty,
  children,
}: {
  title: string;
  intro: string;
  /** What to say if there is nothing in the queue, or empty. */
  empty: string;
  children: ReactNode;
}) {
  const heading = useRef<HTMLHeadingElement>(null);
  // An entry can go away with the button that has the focus. Then the focus goes to the heading.
  const inQueue = useRef(false);
  useEffect(() => {
    if (inQueue.current && document.activeElement === document.body) {
      inQueue.current = false;
      heading.current?.focus();
    }
  });
  return (
    <>
      <h3 ref={heading} tabIndex={-1}>
        {title}
      </h3>
      <p>{intro}</p>
      {empty && <p>{empty}</p>}
      <ol
        className="entries"
        onFocus={() => {
          inQueue.current = true;
        }}
        onBlur={() => {
          inQueue.current = false;
        }}
      >
        {children}
      </ol>
    </>
  );
}

/** An order in a queue, with its progress and why it waits. It can be moved and cancelled. */
export function QueueEntry({
  order: { done, needed, wait },
  name,
  verb,
  words,
  place,
  last,
  leaving,
  moving,
  move,
  cancel,
}: {
  order: { readonly done: number; readonly needed: number; readonly wait: WaitReason };
  name: string;
  /** What the queue does with its entries, for the names of the buttons. */
  verb: string;
  /** Why it waits. */
  words: string;
  place: number;
  last: boolean;
  /** The player has asked to cancel or to move it, and the server has not answered. */
  leaving: boolean;
  moving: boolean;
  move: (position: number) => void;
  cancel: () => void;
}) {
  const sent = leaving ? "Cancelling…" : moving ? "Moving…" : "";
  // A button that is disabled loses the focus, so while an order is under way they only do nothing.
  const act = (action: () => void) => () => sent || action();
  return (
    <li>
      <strong>{name}</strong>
      <p>
        {done} of {needed} min done.{" "}
        <span className={isStuck(wait) ? "blocked" : undefined}>{words}</span>
      </p>
      <progress value={done} max={needed} aria-label={`Progress of ${name}`} />
      <div className="row">
        {place > 0 && (
          <button
            type="button"
            className="button quiet"
            aria-label={`${verb} ${name} earlier`}
            aria-disabled={sent !== ""}
            onClick={act(() => move(place - 1))}
          >
            Earlier
          </button>
        )}
        {!last && (
          <button
            type="button"
            className="button quiet"
            aria-label={`${verb} ${name} later`}
            aria-disabled={sent !== ""}
            onClick={act(() => move(place + 1))}
          >
            Later
          </button>
        )}
        <button
          type="button"
          className="button danger"
          aria-label={`Cancel ${name}`}
          aria-disabled={sent !== ""}
          onClick={act(cancel)}
        >
          Cancel
        </button>
        {sent && <span className="hint">{sent}</span>}
      </div>
    </li>
  );
}
