// Only this file and the scenes may import Phaser. GameView loads them on demand,
// so other pages do not download it.
import { AUTO, Game, Scale } from "phaser";
import type { EventBridge } from "./bridge";
import { MapScene } from "./MapScene";

/** Runs the game inside parent until the signal aborts. */
export function startGame(parent: HTMLElement, bridge: EventBridge, signal: AbortSignal): void {
  const game = new Game({
    type: AUTO,
    parent,
    banner: false,
    scale: { mode: Scale.RESIZE },
    scene: new MapScene(bridge, signal),
  });
  signal.addEventListener("abort", () => game.destroy(true), { once: true });
}
