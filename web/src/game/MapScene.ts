import { Scene } from "phaser";
import type { EventBridge } from "./bridge";

/** The world map. It is empty until P3-11 draws the hexes. */
export class MapScene extends Scene {
  readonly #bridge: EventBridge;
  readonly #signal: AbortSignal;

  constructor(bridge: EventBridge, signal: AbortSignal) {
    super("map");
    this.#bridge = bridge;
    this.#signal = signal;
  }

  create(): void {
    // Phaser starts asynchronously, so React may have removed the game by now.
    if (this.#signal.aborted) {
      return;
    }
    this.#bridge.on(
      "inputEnabled",
      (enabled) => {
        this.input.enabled = enabled;
      },
      this.#signal,
    );
    this.#bridge.emit("ready");
  }
}
