import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import type { EventBridge } from "../../game/bridge";
import { t } from "../../i18n";
import { keepFocus } from "../panel/keepFocus";
import { Encyclopedia, useEncyclopedia } from "./Encyclopedia";
import { INDEX } from "./names";
import { OpenPageContext } from "./openPage";
import { TITLE } from "./words";

/**
 * Opens the pages of the encyclopedia over a match. The match stays where it is below: the address does not change, so
 * the connection, the map, the open panel and what was typed in it all remain.
 */
export function EncyclopediaOverMatch({
  bridge,
  children,
}: {
  bridge: EventBridge;
  children: ReactNode;
}) {
  // The pages that the player went through, the last one open. Empty while the encyclopedia is closed.
  const [pages, setPages] = useState<readonly string[]>([]);
  const opener = useRef<HTMLElement>(undefined);
  const isOpen = pages.length > 0;
  const wanted = useRef(false);
  wanted.current ||= isOpen;
  const encyclopedia = useEncyclopedia(wanted.current);
  const openFirst = useCallback((path: string, from?: HTMLElement) => {
    opener.current = from;
    setPages([path]);
  }, []);
  const openNext = useCallback((path: string) => setPages((old) => [...old, path]), []);
  useMapOff(bridge, isOpen);
  const close = () => {
    setPages([]);
    // The link is gone if the match has changed what it stood in.
    const back = opener.current?.isConnected
      ? opener.current
      : document.querySelector<HTMLElement>(".panel h2, .match-bar button");
    back?.focus();
  };
  const path = pages.at(-1) ?? INDEX;
  return (
    <>
      <OpenPageContext value={openFirst}>{children}</OpenPageContext>
      {isOpen && (
        <OpenPageContext value={openNext}>
          <Dialog
            {...{ path, close }}
            back={pages.length > 1 ? () => setPages(pages.slice(0, -1)) : undefined}
            index={path === INDEX ? undefined : () => openNext(INDEX)}
          >
            <Encyclopedia path={path} {...encyclopedia} />
          </Dialog>
        </OpenPageContext>
      )}
    </>
  );
}

function Dialog({
  path,
  close,
  back,
  index,
  children,
}: {
  path: string;
  close: () => void;
  back: (() => void) | undefined;
  index: (() => void) | undefined;
  children: ReactNode;
}) {
  return (
    <div className="veil">
      <div
        role="dialog"
        aria-modal="true"
        aria-label={TITLE}
        className="dialog encyclopedia"
        // A click between the links leaves the focus in here, so the keys still reach it.
        tabIndex={-1}
        onKeyDown={(event) => {
          if (event.key === "Escape") {
            event.stopPropagation(); // A panel below stays open.
            close();
          } else {
            keepFocus(event);
          }
        }}
      >
        <div className="row">
          {back && (
            <button type="button" className="button quiet" onClick={back}>
              {t("encyclopedia.back")}
            </button>
          )}
          {index && (
            <button type="button" className="button quiet" onClick={index}>
              {t("encyclopedia.allPagesAndSearch")}
            </button>
          )}
          <button type="button" className="button quiet last" onClick={close}>
            {t("encyclopedia.close")}
          </button>
        </div>
        {/* A new page begins at its top. */}
        <div key={path} className="scrolls">
          {children}
        </div>
      </div>
    </div>
  );
}

/** Takes the map its input while the encyclopedia is open. Then the map has it again, unless a panel had taken it. */
function useMapOff(bridge: EventBridge, open: boolean) {
  const others = useRef(true);
  const own = useRef(false);
  useEffect(() => {
    const controller = new AbortController();
    bridge.on(
      "inputEnabled",
      (on) => {
        if (!own.current) {
          others.current = on;
        }
      },
      controller.signal,
    );
    return () => controller.abort();
  }, [bridge]);
  useEffect(() => {
    if (!open) {
      return;
    }
    const tell = (on: boolean) => {
      own.current = true;
      bridge.emit("inputEnabled", on);
      own.current = false;
    };
    tell(false);
    return () => tell(others.current);
  }, [bridge, open]);
}
