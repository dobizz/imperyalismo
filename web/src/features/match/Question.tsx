import { type KeyboardEvent, type ReactNode, useEffect, useId, useRef } from "react";
import type { EventBridge } from "../../game/bridge";

/**
 * Asks over the map before something that cannot be undone. The focus starts on the answer that changes nothing and stays
 * in the dialog, and the map takes no input meanwhile.
 */
export function Question({
  title,
  children,
  yes,
  doing,
  busy,
  problem,
  bridge,
  onYes,
  close,
}: {
  title: string;
  children: ReactNode;
  yes: string;
  /** What the button says while busy. */
  doing: string;
  busy: boolean;
  problem: string;
  bridge: EventBridge;
  onYes: () => void;
  close: () => void;
}) {
  const id = useId();
  const safe = useRef<HTMLButtonElement>(null);
  const sure = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    const before = document.activeElement as HTMLElement | null;
    safe.current?.focus();
    bridge.emit("inputEnabled", false);
    return () => {
      bridge.emit("inputEnabled", true);
      before?.focus();
    };
  }, [bridge]);
  const key = (event: KeyboardEvent) => {
    if (event.key === "Escape") {
      event.stopPropagation();
      close();
    } else if (event.key === "Tab") {
      // The focus stays in the dialog, which has two buttons.
      event.preventDefault();
      (document.activeElement === safe.current ? sure : safe).current?.focus();
    }
  };
  return (
    <div className="veil">
      <div
        role="alertdialog"
        aria-modal="true"
        aria-labelledby={`${id}-title`}
        aria-describedby={`${id}-text`}
        className="dialog stack"
        onKeyDown={key}
      >
        <h2 id={`${id}-title`}>{title}</h2>
        <div id={`${id}-text`} className="stack">
          {children}
        </div>
        {problem && <p role="alert">{problem}</p>}
        <div className="row">
          <button ref={safe} type="button" className="button quiet" onClick={close}>
            Keep playing
          </button>
          <button
            ref={sure}
            type="button"
            className="button danger"
            aria-disabled={busy}
            onClick={() => busy || onYes()}
          >
            {busy ? doing : yes}
          </button>
        </div>
      </div>
    </div>
  );
}
