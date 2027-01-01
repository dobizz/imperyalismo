// Draws the marks of the fights and plays their sounds. They are decoration: nothing waits for them, and
// they stay where they began, also if the unit moves on or is gone.
import type { GameObjects, Scene } from "phaser";
import { isVisible, type Size, type View, wrap } from "./camera";
import { EFFECT_PIXELS } from "./effectSheet";
import { EFFECTS, type Effect, EffectPool, type Look, lookAt, PUSH } from "./effects";
import type { FightEvent } from "./fights";
import type { Slot } from "./figures";
import { type Place, shortWay } from "./hex";
import type { CombatSound } from "./sound";

/** The width of a mark, in figures. Both reach out from under the figure, which hides the middle. */
const DAMAGE_SIZE = 1.65;
const ROUT_SIZE = 1.9;
/** It reaches out from under a unit that has taken the place of the one that is gone. */
const LOSS_SIZE = 1.4;
/** How much of the width of the two figures an attack leaves out, so that it shows between them. */
const CLEAR = 0.66;
/** An attack that is shorter than this on the screen could not be read, so it is left out. */
const SHORTEST = 6;
/** If nothing was drawn for so long, in milliseconds, the page was hidden and what happened then is over. */
const HIDDEN = 1000;

export interface FightDeps {
  /** Where the figure of a unit is drawn, if it is on the map. */
  figure(id: bigint, zoom: number): Slot | undefined;
  /** Where the figure of a unit would be that is alone on a hex. */
  place(hex: Place, zoom: number): Slot;
  /** Plays a sound of a unit. */
  play(name: CombatSound, unit: bigint): void;
  /** Whether the player asked for no motion, now. */
  readonly still: { readonly matches: boolean };
}

export class FightLayer {
  readonly #deps: FightDeps;
  readonly #pool = new EffectPool();
  /** One for each mark of the pool, in the same order. No others are ever made. */
  readonly #images: GameObjects.Image[];
  readonly #look: Look = { x: 0, y: 0, size: 0, alpha: 0 };
  #waiting: FightEvent[] = [];
  #lastFrame = Number.NEGATIVE_INFINITY;

  constructor(
    scene: Scene,
    texture: string,
    depth: { damage: number; attacks: number },
    deps: FightDeps,
  ) {
    this.#deps = deps;
    this.#images = this.#pool.all.map(({ kind }) =>
      scene.add
        .image(0, 0, texture, EFFECTS.indexOf(kind))
        .setDepth(kind === "attack" ? depth.attacks : depth.damage)
        .setVisible(false),
    );
  }

  /** Takes what has happened to the units of the newest view. It is marked with the next frame. */
  show(events: readonly FightEvent[], now: number): void {
    if (now - this.#lastFrame < HIDDEN) {
      this.#waiting.push(...events);
    }
  }

  /** Draws the next frame. Call it after the units have been drawn. */
  draw(view: View, screen: Size, now: number): void {
    this.#lastFrame = now;
    if (this.#waiting.length > 0) {
      for (const event of this.#waiting) {
        this.#start(event, view, screen, now);
      }
      this.#waiting = [];
    }
    const look = this.#look;
    for (let i = 0; i < this.#images.length; i++) {
      const effect = this.#pool.all[i] as Effect;
      if (!effect.active) {
        continue;
      }
      const image = this.#images[i] as GameObjects.Image;
      if (now >= effect.end) {
        effect.active = false;
        image.setVisible(false);
        continue;
      }
      lookAt(effect, now, look);
      image
        .setPosition(look.x, look.y)
        .setScale(look.size / EFFECT_PIXELS)
        .setRotation(effect.angle)
        .setAlpha(look.alpha)
        .setVisible(true);
    }
  }

  /** Marks something that happened, if it is on the screen. What cannot be seen is not heard either. */
  #start(event: FightEvent, view: View, screen: Size, now: number): void {
    const { zoom } = view;
    const at =
      event.kind === "loss"
        ? this.#deps.place(event.at, zoom)
        : this.#deps.figure(event.unit, zoom);
    if (!at) {
      return;
    }
    const { size } = at;
    const box = { left: at.x - size, top: at.y - size, width: 2 * size, height: 2 * size };
    if (!isVisible(box, view, screen)) {
      return;
    }
    const still = this.#deps.still.matches;
    if (event.kind === "loss") {
      // It has no sound. What the player has lost is also told beside the map.
      this.#pool.start("loss", at, size * LOSS_SIZE, 0, now, still);
      return;
    }
    if (event.kind !== "attack") {
      const damage = event.kind === "damage";
      const width = size * (damage ? DAMAGE_SIZE : ROUT_SIZE);
      if (this.#pool.start(event.kind, at, width, 0, now, still)) {
        this.#deps.play(damage ? "sound.combat.hit" : "sound.combat.rout", event.unit);
      }
      return;
    }
    const target = this.#deps.figure(event.target, zoom);
    if (!target) {
      return;
    }
    const dx = shortWay(at.x, target.x);
    const dy = target.y - at.y;
    const length = (Math.hypot(dx, dy) - (CLEAR * (size + target.size)) / 2) / (1 + PUSH);
    if (length * zoom < SHORTEST) {
      return;
    }
    // Halfway between the edges of the two, which may differ in size.
    const part = 0.5 + (CLEAR * (size - target.size)) / 4 / Math.hypot(dx, dy);
    const middle = { x: wrap(at.x + dx * part), y: at.y + dy * part };
    if (this.#pool.start("attack", middle, length, Math.atan2(dy, dx), now, still)) {
      this.#deps.play(attackSound(event.by), event.unit);
    }
  }
}

/** What an attack by a class of units sounds like. */
export function attackSound(name: string): CombatSound {
  return name === "artillery" || name === "navy"
    ? "sound.combat.cannon"
    : name === "ranged"
      ? "sound.combat.shot"
      : "sound.combat.melee";
}
