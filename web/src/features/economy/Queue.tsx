import { type ReactNode, useEffect, useRef } from "react";
import { t } from "../../i18n";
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
  earlier,
  later,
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
  /** The names of the buttons that move it, which say what the queue does with its entries. */
  earlier: string;
  later: string;
  /** Why it waits. */
  words: string;
  place: number;
  last: boolean;
  /** The player has asked to cancel or to move it, and the view does not show it yet. */
  leaving: boolean;
  moving: boolean;
  move: (position: number) => void;
  cancel: () => void;
}) {
  const sent = leaving ? t("economy.cancelling") : moving ? t("economy.moving") : "";
  // A button that is disabled loses the focus, so while an order is under way they only do nothing.
  const act = (action: () => void) => () => sent || action();
  return (
    <li>
      <strong>{name}</strong>
      <p>
        {t("economy.ofMinDone", { done, needed })}{" "}
        <span className={isStuck(wait) ? "blocked" : undefined}>{words}</span>
      </p>
      <progress value={done} max={needed} aria-label={t("economy.progressOf", { name })} />
      <div className="row">
        {place > 0 && (
          <button
            type="button"
            className="button quiet"
            aria-label={earlier}
            aria-disabled={sent !== ""}
            onClick={act(() => move(place - 1))}
          >
            {t("economy.earlier")}
          </button>
        )}
        {!last && (
          <button
            type="button"
            className="button quiet"
            aria-label={later}
            aria-disabled={sent !== ""}
            onClick={act(() => move(place + 1))}
          >
            {t("economy.later")}
          </button>
        )}
        <button
          type="button"
          className="button danger"
          aria-label={t("economy.cancel2", { name })}
          aria-disabled={sent !== ""}
          onClick={act(cancel)}
        >
          {t("economy.cancel")}
        </button>
        {sent && <span className="hint">{sent}</span>}
      </div>
    </li>
  );
}
