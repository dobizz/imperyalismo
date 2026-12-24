// Where units are drawn between two views. It knows no clock and draws nothing: callers say what
// time it is, in milliseconds.
import { HEX_WIDTH, type Place, type Point, placeCentre, shortWay, WORLD_WIDTH } from "./hex";

/** One tick of the simulation. */
export const TICK = 200;
/**
 * How far in the past units are drawn. To glide towards the next view it must have arrived, which
 * takes one tick, so this leaves 200 ms for views that come late.
 */
export const DELAY = 2 * TICK;
/** Units that got further than this between two views stand there at once, instead of gliding. */
const LONGEST_GLIDE = 3 * HEX_WIDTH + 1;
/** After a longer gap between two views, all units stand where they are at once. */
const LONGEST_GAP = 5 * TICK;
/** Units are drawn this much faster or slower at most, to get back to the right delay. */
const MOST_HURRY = 0.1;
/** An error in the delay of this much is made up for at that pace. A smaller one takes less. */
const FULL_HURRY = 500;
/** An error in the delay beyond this, such as after the page was hidden, is not made up for. */
const HOPELESS = 1000;
/** The number of views that the delay of the network is judged by: five seconds. */
const VIEWS = 25;
/** A unit has only a few glides ahead, unless nothing is drawn because the page is hidden. */
const MOST_GLIDES = 10;

/** The step that a unit is on, as the server says: where to, and from which tick to which. */
export interface Step extends Place {
  readonly fromTick: number;
  readonly toTick: number;
}

/** A unit to draw. */
export interface Marcher extends Place {
  readonly step?: Step | undefined;
}

interface Glide {
  /** In the time of the match. */
  start: number;
  end: number;
  from: Point;
  /** From `from` by the short way, so it may be past the seam. */
  to: Point;
}

interface Track {
  place: Marcher;
  /** The step that the last glide goes along, if it is one. */
  step?: Step | undefined;
  /** The middle of the hex of the newest view. */
  at: Point;
  /** What is still to be drawn before the unit gets there. */
  glides: Glide[];
}

/**
 * Draws units a little in the past. A unit on a step glides along it, as the server says when it left
 * and when it gets there. Others glide between the hexes of two views that have both arrived. So it
 * never guesses or draws beyond the newest view, and a late view does not stop them.
 *
 * The time of the match runs in ticks of 200 ms. The view with the least delay so far tells how it
 * relates to the caller's clock.
 */
export class Motion<Id> {
  readonly #tracks = new Map<Id, Track>();
  readonly #gliding = new Set<Track>();
  /** The caller's clock minus the time of the match, for the last few views. */
  #offsets: number[] = [];
  /** The time of the match of the newest view. */
  #newest = 0;
  /** The time of the match that is drawn. It never runs back or beyond the newest view. */
  #drawn = 0;
  #now = 0;
  #held = false;
  #units: ReadonlyMap<Id, Marcher> | undefined;

  /** Whether a unit is on its way. */
  get moving(): boolean {
    return !this.#held && this.#gliding.size > 0;
  }

  /** Takes the units of a new view. If it is `fresh`, they do not glide from where they were. */
  receive(units: ReadonlyMap<Id, Marcher>, tick: number, now: number, fresh = false): void {
    const time = tick * TICK;
    const before = this.#newest;
    const jump = fresh || !this.#units || time <= before || time - before > LONGEST_GAP;
    // The next view came too late, so the ones before it tell nothing about the delay any more.
    if (jump || this.#drawn >= before) {
      this.#offsets = [];
    }
    this.#offsets.push(now - time);
    if (this.#offsets.length > VIEWS) {
      this.#offsets.shift();
    }
    this.#newest = time;
    this.#held = false;
    if (jump) {
      this.#drawn = time - DELAY;
      this.#now = now;
      this.#tracks.clear();
      this.#gliding.clear();
    }
    if (jump || units !== this.#units) {
      this.#update(units, before, time);
    }
    this.#units = units;
  }

  #update(units: ReadonlyMap<Id, Marcher>, start: number, end: number): void {
    for (const [id, place] of units) {
      const track = this.#tracks.get(id);
      if (!track) {
        const added: Track = { place, at: placeCentre(place), glides: [] };
        this.#tracks.set(id, added);
        if (place.step) {
          this.#walk(added, place.step, place.step.fromTick * TICK);
        }
      } else if (track.place !== place) {
        this.#move(track, place, start, end);
      }
    }
    // The tracks hold all units by now, so more of them means that some are gone.
    if (this.#tracks.size > units.size) {
      for (const [id, track] of this.#tracks) {
        if (!units.has(id)) {
          this.#tracks.delete(id);
          this.#gliding.delete(track);
        }
      }
    }
  }

  /** Takes what a view says about a unit that is drawn already. `start` is the time of the one before. */
  #move(track: Track, place: Marcher, start: number, end: number): void {
    const moved = place.column !== track.place.column || place.row !== track.place.row;
    const old = track.step;
    const { step } = place;
    track.place = place;
    if (!moved && sameStep(old, step)) {
      return;
    }
    track.step = undefined;
    // The glide along a step that is over leads to the new hex by itself.
    const arrived = moved && old && sameHex(old, place) && old.toTick * TICK <= end;
    if (arrived) {
      track.at = placeCentre(place);
    } else if (moved || old) {
      const from = old ? this.#cut(track, start) : track.at;
      track.at = placeCentre(place);
      this.#glide(track, start, end, from, track.at);
    }
    if (step) {
      // Not before the last view, so that the unit does not jump ahead.
      this.#walk(track, step, Math.max(step.fromTick * TICK, start));
    }
  }

  /**
   * Ends the last glide at a time, because the unit no longer goes that way after it. Returns where
   * the unit is then.
   */
  #cut(track: Track, time: number): Point {
    const last = track.glides.at(-1);
    if (!last || last.end <= time) {
      return last?.to ?? track.at;
    }
    if (last.start >= time) {
      track.glides.pop();
      return last.from;
    }
    const to = along(last, time);
    last.to = to;
    last.end = time;
    return to;
  }

  #walk(track: Track, step: Step, start: number): void {
    track.step = step;
    this.#glide(track, start, step.toTick * TICK, track.at, placeCentre(step));
  }

  #glide(track: Track, start: number, end: number, from: Point, target: Point): void {
    const to = { x: from.x + shortWay(from.x, target.x), y: target.y };
    const distance = Math.hypot(to.x - from.x, to.y - from.y);
    if (distance > LONGEST_GLIDE) {
      track.glides = [];
      this.#gliding.delete(track);
    } else if (distance > 0) {
      track.glides.push({ start, end, from, to });
      if (track.glides.length > MOST_GLIDES) {
        track.glides.shift();
      }
      this.#gliding.add(track);
    }
  }

  /** Stops all units where they are drawn, until the next view, which must be fresh. */
  hold(): void {
    this.#held = true;
  }

  /** Lets time pass. Returns whether a unit has arrived. */
  advance(now: number): boolean {
    const passed = Math.max(0, now - this.#now);
    this.#now = now;
    if (this.#held || this.#offsets.length === 0) {
      return false;
    }
    const right = now - Math.min(...this.#offsets) - DELAY;
    const error = right - (this.#drawn + passed);
    const hurry = Math.max(-MOST_HURRY, Math.min(MOST_HURRY, error / FULL_HURRY));
    const next = Math.abs(error) > HOPELESS ? right : this.#drawn + passed * (1 + hurry);
    this.#drawn = Math.max(this.#drawn, Math.min(next, this.#newest));

    const before = this.#gliding.size;
    for (const track of this.#gliding) {
      while (track.glides[0] && track.glides[0].end <= this.#drawn) {
        track.glides.shift();
      }
      if (track.glides.length === 0) {
        this.#gliding.delete(track);
      }
    }
    return this.#gliding.size < before;
  }

  /** Where to draw a unit of the newest view, in the world. */
  position(id: Id): Point {
    const track = this.#tracks.get(id) as Track;
    const [glide] = track.glides;
    if (!glide) {
      return track.at;
    }
    const { x, y } = along(glide, this.#drawn);
    return { x: (x + WORLD_WIDTH) % WORLD_WIDTH, y };
  }

  /** Names the way that a unit has ahead. Units on one hex with the same way are drawn together. */
  way(id: Id): string {
    const { glides } = this.#tracks.get(id) as Track;
    return glides
      .map(({ start, end, from, to }) => `${start}:${end}:${from.x}:${from.y}:${to.x}:${to.y}`)
      .join();
  }
}

/** Where a glide is at a time, which may be before it starts. The x may be past the seam. */
function along({ start, end, from, to }: Glide, time: number): Point {
  const part = Math.max(0, (time - start) / (end - start));
  return { x: from.x + (to.x - from.x) * part, y: from.y + (to.y - from.y) * part };
}

const sameHex = (a: Place, b: Place) => a.column === b.column && a.row === b.row;

function sameStep(a: Step | undefined, b: Step | undefined): boolean {
  return (
    a === b || (!!a && !!b && sameHex(a, b) && a.fromTick === b.fromTick && a.toTick === b.toTick)
  );
}
