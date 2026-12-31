import type { Box } from "./camera";
import type { Point } from "./hex";
import type { OverlayArea } from "./overlayLooks";

/** A siege or an occupation at a town. */
export interface SiegeMark {
  readonly hex: number;
  /** How much of a siege is done, from 0 to 1. Missing for an occupation. */
  readonly done?: number;
  /** The player's nation is the one that besieges or occupies. */
  readonly own: boolean;
  /** How long it takes yet, or how it stands. */
  readonly text: string;
}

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
  /** React to Phaser: make the map larger by this factor around its middle. */
  zoom: number;
  /** React to Phaser: move the camera by whole hexes. */
  step: Point;
  /** React to Phaser: the keyboard points at the middle of the screen, or no longer does. */
  aiming: boolean;
  /** React to Phaser: a click on the middle of the screen, with Shift or without. */
  clickMiddle: { readonly add: boolean };
  /** React to Phaser: false while a panel or dialog owns the mouse and keyboard. */
  inputEnabled: boolean;
  /** Phaser to React: a click or tap on the map, without a drag. */
  hexClicked: {
    /** The index of the hex: row times the width of the map, plus column. */
    readonly hex: number;
    /** The player's own units of the figure under the pointer. */
    readonly own: readonly bigint[];
    /** The second mouse button, which is the right one. */
    readonly second: boolean;
    /** Shift was held. */
    readonly add: boolean;
    readonly touch: boolean;
  };
  /** Phaser to React: the hex under the mouse, or nothing. `second` while that button is held. */
  hexHovered: { readonly hex: number | undefined; readonly second: boolean };
  /** Phaser to React: the player's own units in the box that was drawn. */
  unitsBoxed: { readonly ids: readonly bigint[]; readonly add: boolean };
  /** React to Phaser: the next drag draws a box, also without Shift. */
  boxMode: boolean;
  /** React to Phaser: the units with a ring around them. */
  selected: ReadonlySet<bigint>;
  /** React to Phaser: the parts of the map to colour, in place of those before. */
  overlay: readonly OverlayArea[];
  /** React to React: another overlay takes the place of the one before. It is named by its own object. */
  overlayTurn: object;
  /** React to Phaser: the sieges and occupations to show at their towns. */
  sieges: readonly SiegeMark[];
  /** React to React: the next click on the map chooses a province, and gives no order to units. */
  picking: boolean;
  /** React to Phaser: ways to draw, each as the indexes of its hexes from start to end. */
  ways: {
    /** The ways that an order would take, as far as the client can tell. */
    readonly preview: readonly (readonly number[])[];
    /** The routes that the server reports. */
    readonly routes: readonly (readonly number[])[];
  };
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
