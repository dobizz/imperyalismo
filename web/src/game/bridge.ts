import type { Box } from "./camera";
import type { Point } from "./hex";

/** What React and Phaser tell each other. Each name maps to the data it carries. */
export interface GameEvents {
  /** Phaser to React: the map is drawn and the scene hears events. Earlier ones are lost. */
  ready: undefined;
  /** Phaser to React: the map cannot be shown. */
  failed: undefined;
  /** Phaser to React: a picture of the whole known map, as a data URL. */
  overview: string;
  /** Phaser to React: the parts of the map on the screen, in fractions of it. */
  view: readonly Box[];
  /** React to Phaser: look at this place, in fractions of the map. */
  centreOn: Point;
  /** React to Phaser: false while a panel or dialog owns the mouse and keyboard. */
  inputEnabled: boolean;
}

type Listener<Data> = (data: Data) => void;

/** Carries typed events between the two, so neither holds a reference to the other. */
export class EventBridge<Events extends object = GameEvents> {
  readonly #listeners: { [Name in keyof Events]?: Set<Listener<Events[Name]>> } = {};

  /** Calls the listener for each event until the signal aborts. */
  on<Name extends keyof Events>(
    name: Name,
    listener: Listener<Events[Name]>,
    signal: AbortSignal,
  ): void {
    if (signal.aborted) {
      return;
    }
    // Wrapped, so adding one function twice gives two independent subscriptions.
    const entry: Listener<Events[Name]> = (data) => listener(data);
    let listeners = this.#listeners[name];
    if (!listeners) {
      listeners = new Set();
      this.#listeners[name] = listeners;
    }
    listeners.add(entry);
    signal.addEventListener("abort", () => listeners.delete(entry), { once: true });
  }

  /** The data argument is left out for events that carry none. */
  emit<Name extends keyof Events>(
    name: Name,
    ...[data]: Events[Name] extends undefined ? [] : [data: Events[Name]]
  ): void {
    // A listener that is removed during the loop is not called any more.
    for (const listener of this.#listeners[name] ?? []) {
      listener(data as Events[Name]);
    }
  }
}
