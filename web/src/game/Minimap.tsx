import { type KeyboardEvent, type PointerEvent, useEffect, useState } from "react";
import { t } from "../i18n";
import { ARROWS } from "./arrows";
import type { EventBridge } from "./bridge";
import type { Box } from "./camera";

/** How much of the map an arrow key moves the camera. */
const KEY_STEP = 0.1;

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

  /** Moves the camera by a tenth of the map. The scene must not hear the key, or it would move as well. */
  function moveByKey(event: KeyboardEvent) {
    const arrow = ARROWS[event.key];
    const [first] = areas;
    if (!arrow || !first || event.ctrlKey || event.metaKey || event.altKey) {
      return;
    }
    event.preventDefault();
    event.stopPropagation();
    // The camera sees two parts if it reaches over the seam, the western one first.
    const width = areas.reduce((sum, area) => sum + area.width, 0);
    const x = first.left + width / 2 + arrow.x * KEY_STEP;
    const y = first.top + first.height / 2 + arrow.y * KEY_STEP;
    bridge.emit("centreOn", { x: (x + 1) % 1, y: Math.min(1, Math.max(0, y)) });
  }

  if (!image) {
    return null;
  }
  return (
    <div
      className="minimap"
      role="application"
      aria-label={t("map.minimap")}
      aria-description={t("map.minimapKeys")}
      // biome-ignore lint/a11y/noNoninteractiveTabindex: the arrow keys move the camera
      tabIndex={0}
      onKeyDown={moveByKey}
      onPointerDown={(event) => {
        event.currentTarget.setPointerCapture(event.pointerId);
        moveCamera(event);
      }}
      onPointerMove={moveCamera}
    >
      <img
        src={image}
        alt=""
        draggable={false}
        style={{ position: "absolute", width: "100%", height: "100%" }}
      />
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
    </div>
  );
}
