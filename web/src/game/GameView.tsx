import { type KeyboardEvent, useEffect, useId, useRef, useState } from "react";
import { t } from "../i18n";
import { ARROWS } from "./arrows";
import type { EventBridge } from "./bridge";
import { Minimap } from "./Minimap";
import type { MapSource } from "./mapSource";

type Status = "loading" | "ready" | "failed";

/** How much larger or smaller a key makes the map. */
const ZOOM_STEP = 1.25;

/** What a key does on the map. The scene listens for the arrows alone, and the panel of the units for its own keys. */
function onKey(event: KeyboardEvent, bridge: EventBridge) {
  if (event.ctrlKey || event.metaKey || event.altKey) {
    return;
  }
  const { key, shiftKey } = event;
  const arrow = ARROWS[key];
  if (key === "+" || key === "=") {
    bridge.emit("zoom", ZOOM_STEP);
  } else if (key === "-") {
    bridge.emit("zoom", 1 / ZOOM_STEP);
  } else if (key === " ") {
    bridge.emit("clickMiddle", { add: shiftKey });
  } else if (arrow && shiftKey) {
    bridge.emit("step", arrow);
  } else {
    if (arrow) {
      bridge.emit("aiming", true);
    }
    return;
  }
  bridge.emit("aiming", true);
  event.preventDefault();
  event.stopPropagation();
}

/** Runs the Phaser game for as long as it is mounted, and fills its container. */
export function GameView({ bridge, source }: { bridge: EventBridge; source: MapSource }) {
  const host = useRef<HTMLDivElement>(null);
  const keys = useId();
  const [status, setStatus] = useState<Status>("loading");

  useEffect(() => {
    // React fills the ref before it runs effects.
    const parent = host.current as HTMLDivElement;
    // Aborting ends everything this mount started, however far it got. StrictMode
    // mounts twice in a row: its first mount ends before Phaser has loaded.
    const controller = new AbortController();
    const { signal } = controller;
    setStatus("loading");
    bridge.on("ready", () => setStatus("ready"), signal);
    bridge.on("failed", () => setStatus("failed"), signal);
    import("./startGame")
      .then(({ startGame }) => {
        if (!signal.aborted) {
          startGame(parent, bridge, source, signal);
        }
      })
      .catch((error: unknown) => {
        if (!signal.aborted) {
          console.error("The map could not start.", error);
          setStatus("failed");
        }
      });
    return () => {
      controller.abort();
      // Phaser removes its canvas a frame later, when a new mount may already have its own.
      parent.replaceChildren();
    };
  }, [bridge, source]);

  return (
    <>
      {status === "loading" && <p role="status">{t("map.loadingTheMap")}</p>}
      {status === "failed" && <p role="alert">{t("map.theMapCouldNotBeLoaded")}</p>}
      {/* An application, so that a screen reader hands the keys on. Everything on the map is in panels as well. */}
      <div
        ref={host}
        className="map"
        role="application"
        aria-label={t("map.map")}
        aria-describedby={keys}
        // biome-ignore lint/a11y/noNoninteractiveTabindex: the keyboard moves the map, as described
        tabIndex={0}
        onKeyDown={(event) => onKey(event, bridge)}
        onPointerDown={() => bridge.emit("aiming", false)}
        onBlur={() => bridge.emit("aiming", false)}
      />
      <div className="crosshair" aria-hidden="true" />
      <p id={keys} hidden>
        {t("map.keys")}
      </p>
      <Minimap bridge={bridge} />
    </>
  );
}
