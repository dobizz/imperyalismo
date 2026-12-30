import { type PointerEvent, useEffect, useState } from "react";
import { t } from "../i18n";
import type { EventBridge } from "./bridge";
import type { Box } from "./camera";

const percent = (fraction: number) => `${100 * fraction}%`;

/** The whole map in a corner. It shows what the camera sees, and moves it by click or drag. */
export function Minimap({ bridge }: { bridge: EventBridge }) {
  const [image, setImage] = useState<string>();
  const [areas, setAreas] = useState<readonly Box[]>([]);

  useEffect(() => {
    const controller = new AbortController();
    bridge.on("overview", setImage, controller.signal);
    bridge.on("view", setAreas, controller.signal);
    return () => controller.abort();
  }, [bridge]);

  function moveCamera(event: PointerEvent<HTMLElement>) {
    if (event.buttons === 0) {
      return;
    }
    const box = event.currentTarget.getBoundingClientRect();
    bridge.emit("centreOn", {
      x: (event.clientX - box.left) / box.width,
      y: (event.clientY - box.top) / box.height,
    });
  }

  if (!image) {
    return null;
  }
  return (
    <section
      aria-label={t("map.minimap")}
      onPointerDown={(event) => {
        event.currentTarget.setPointerCapture(event.pointerId);
        moveCamera(event);
      }}
      onPointerMove={moveCamera}
      style={{
        position: "absolute",
        right: 12,
        bottom: 12,
        width: 300,
        height: 108,
        overflow: "hidden",
        outline: "2px solid #1c1b22",
        cursor: "pointer",
        touchAction: "none",
      }}
    >
      <img src={image} alt="" draggable={false} style={{ width: "100%", height: "100%" }} />
      {areas.map((area) => (
        <div
          key={area.left}
          data-testid="minimap-view"
          style={{
            position: "absolute",
            left: percent(area.left),
            top: percent(area.top),
            width: percent(area.width),
            height: percent(area.height),
            boxSizing: "border-box",
            border: "1px solid #fff",
            pointerEvents: "none",
          }}
        />
      ))}
    </section>
  );
}
