import { seatLetter } from "./heraldry";
import { hexCentre, type Point, shortWay } from "./hex";
import { hexIndex, type KnownMap } from "./worldMap";

/**
 * Where the letter of each nation stands when the towns are too small to have one: at the town of the nation that is
 * nearest to all its others, as far as the player knows them. So it is always on its land.
 */
export function letterPlaces({ towns, owner }: KnownMap): Map<number, Point> {
  const byOwner = new Map<number, Point[]>();
  for (const { col, row } of towns) {
    const nation = owner[hexIndex(col, row)] as number;
    if (seatLetter(nation)) {
      const places = byOwner.get(nation) ?? [];
      places.push(hexCentre(col, row));
      byOwner.set(nation, places);
    }
  }
  const middles = new Map<number, Point>();
  for (const [nation, places] of byOwner) {
    let least = Number.POSITIVE_INFINITY;
    for (const place of places) {
      const sum = places.reduce(
        (sum, { x, y }) => sum + Math.hypot(shortWay(place.x, x), y - place.y),
        0,
      );
      if (sum < least) {
        least = sum;
        middles.set(nation, place);
      }
    }
  }
  return middles;
}

/** The letters that have room if each is as wide and as high as this in the world. An earlier seat goes before a later one. */
export function withRoom(places: ReadonlyMap<number, Point>, size: number): Map<number, Point> {
  const kept = new Map<number, Point>();
  for (const [owner, place] of [...places].sort(([a], [b]) => a - b)) {
    const covers = [...kept.values()].some(
      ({ x, y }) => Math.abs(shortWay(x, place.x)) < size && Math.abs(y - place.y) < size,
    );
    if (!covers) {
      kept.set(owner, place);
    }
  }
  return kept;
}
