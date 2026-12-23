// Only this file and the scenes may import Phaser. GameView loads them on demand,
// so other pages do not download it.
import { Game, Scale, WEBGL } from "phaser";
import type { EventBridge } from "./bridge";
import { MapScene } from "./MapScene";
import type { MapSource } from "./mapSource";

/** Runs the game inside parent until the signal aborts, with the map from a source. */
export function startGame(
  parent: HTMLElement,
  bridge: EventBridge,
  source: MapSource,
  signal: AbortSignal,
): void {
  const game = new Game({
    // The map needs it, and every browser has it. Without it the constructor throws.
    type: WEBGL,
    parent,
    banner: false,
    scale: { mode: Scale.RESIZE },
    disableContextMenu: true,
    backgroundColor: "#2b2a33",
    // Smaller copies of the tiles, so that they do not flicker when zoomed out.
    // The tiles have soft edges of their own, so antialiasGL would only cost time.
    render: { mipmapFilter: "LINEAR_MIPMAP_LINEAR", antialiasGL: false },
    scene: new MapScene(bridge, signal, source),
  });
  signal.addEventListener("abort", () => game.destroy(true), { once: true });
}
