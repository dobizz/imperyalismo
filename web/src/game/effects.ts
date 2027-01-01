// The marks of a fight on the map: which are there, for how long, and how each looks. It knows no clock and
// draws nothing. All of them are made at the start and used again, so that a battle makes no garbage.
import type { Point } from "./hex";

/** The marks, in the order of their frames. Each has a shape of its own, so that none is told by colour. */
export const EFFECTS = ["rout", "attack", "damage", "loss"] as const;
export type EffectKind = (typeof EFFECTS)[number];

/** How many marks of a kind there are at most. What is beyond that is left out. */
export const MOST: Readonly<Record<EffectKind, number>> = {
  ...{ rout: 40, attack: 200, damage: 200, loss: 40 },
};
/** How long a mark stays, in milliseconds. None comes back at its place earlier, so nothing flashes fast. */
export const LIFE: Readonly<Record<EffectKind, number>> = {
  ...{ rout: 2000, attack: 700, damage: 700, loss: 3000 },
};
/** The same without motion. It is longer than a round of combat, so that the mark of a fight stays put. */
export const STILL_LIFE = 1300;

/** How far an attack moves in all, in its own length. */
export const PUSH = 0.1;

export interface Effect {
  readonly kind: EffectKind;
  active: boolean;
  /** Its middle in the world. */
  x: number;
  y: number;
  /** Its width in the world. */
  size: number;
  /** Clockwise from the east. */
  angle: number;
  start: number;
  end: number;
  /** It neither moves nor fades. */
  still: boolean;
}

/** How a mark looks at one time. */
export interface Look {
  x: number;
  y: number;
  size: number;
  alpha: number;
}

export class EffectPool {
  /** Every mark there can be. The list never changes. */
  readonly all: readonly Effect[] = EFFECTS.flatMap((kind) =>
    Array.from({ length: MOST[kind] }, () => ({
      ...{ kind, active: false, x: 0, y: 0, size: 0, angle: 0, start: 0, end: 0, still: false },
    })),
  );

  /**
   * Marks a place in the world. If the same mark is there already it is not started again, and a still one
   * stays longer. Returns whether the place has the mark now, which it does not if there are too many.
   */
  start(
    kind: EffectKind,
    { x, y }: Point,
    size: number,
    angle: number,
    now: number,
    still: boolean,
  ): boolean {
    let free: Effect | undefined;
    for (const effect of this.all) {
      if (effect.kind !== kind) {
        continue;
      }
      if (!effect.active) {
        free ??= effect;
      } else if (
        Math.abs(effect.x - x) < 1 &&
        Math.abs(effect.y - y) < 1 &&
        effect.angle === angle
      ) {
        if (effect.still) {
          effect.end = now + STILL_LIFE;
        }
        return true;
      }
    }
    if (!free) {
      return false;
    }
    free.active = true;
    free.x = x;
    free.y = y;
    free.size = size;
    free.angle = angle;
    free.start = now;
    free.end = now + (still ? Math.max(STILL_LIFE, LIFE[kind]) : LIFE[kind]);
    free.still = still;
    return true;
  }
}

/** Works out how a mark looks, into an object of the caller because this runs for each one in each frame. */
export function lookAt(effect: Effect, now: number, look: Look): void {
  const { kind, x, y, size, angle, start, end, still } = effect;
  look.x = x;
  look.y = y;
  look.size = size;
  look.alpha = 1;
  if (still) {
    return;
  }
  const part = Math.min(1, Math.max(0, (now - start) / (end - start)));
  // Whole for the first half, and then it fades.
  look.alpha = Math.min(1, 2 * (1 - part));
  if (kind === "attack") {
    // It pushes a little towards the target.
    const way = (part - 0.5) * PUSH * size;
    look.x = x + Math.cos(angle) * way;
    look.y = y + Math.sin(angle) * way;
  } else if (kind === "damage") {
    look.size = size * (0.85 + 0.15 * part);
  } else if (kind === "rout") {
    look.y = y + 0.12 * size * part;
  }
}
