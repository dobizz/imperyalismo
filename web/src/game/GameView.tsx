import { useEffect, useRef, useState } from "react";
import { t } from "../i18n";
import type { EventBridge } from "./bridge";
import { Minimap } from "./Minimap";
import type { MapSource } from "./mapSource";

type Status = "loading" | "ready" | "failed";

/** Runs the Phaser game for as long as it is mounted, and fills its container. */
export function GameView({ bridge, source }: { bridge: EventBridge; source: MapSource }) {
  const host = useRef<HTMLDivElement>(null);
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
      <div ref={host} style={{ position: "absolute", inset: 0 }} />
      <Minimap bridge={bridge} />
    </>
  );
}
