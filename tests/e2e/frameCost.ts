import { cpus } from "node:os";
import type { Page } from "@playwright/test";

// How long a script takes says as much about the computer, and what else it does, as about the script. So just before
// each frame the same processor does a fixed piece of work, the yardstick, and the tests compare the two. The yardstick
// does by hand what the map does for 3,000 units: it goes through many small objects, puts them into groups by their
// names and writes numbers for the graphics card. A simpler one that fits into the cache of the processor makes the map
// look 1.5 times as slow on a runner of CI as on a Mac. Whoever changes it has to find the limits of the tests anew.

declare global {
  interface Window {
    frameCost: { work: number[]; yardstick: number[]; times: number[] };
  }
}

/** Measures the scripts of each frame, and the yardstick beside them, in every page from now on. */
export async function measureFrames(page: Page) {
  await page.addInitScript(() => {
    const places = Array.from({ length: 3000 }, (_, i) => {
      const [column, row] = [i % 17, i % 13];
      return {
        ...{ id: BigInt(i + 1), column, row, owner: i % 3 ? "a" : "b", type: `${i % 4}` },
        ...{ from: { x: column, y: row }, to: { x: column + 1, y: row } },
      };
    });
    const units = new Map(places.map((unit) => [unit.id, unit]));
    const numbers = new Float32Array(3000 * 40);
    let round = 0;
    const yardstick = () => {
      round++;
      const hexes = new Map<number, Map<string, typeof places>>();
      for (const [id, { column, row, owner, type, from, to }] of units) {
        const copy = { id, column, row, owner, type, from, to };
        const hex = row * 400 + column;
        let groups = hexes.get(hex);
        if (!groups) {
          groups = new Map();
          hexes.set(hex, groups);
        }
        const name = `${owner}:${type}:${from.x}:${from.y}:${to.x}:${to.y}`;
        const group = groups.get(name);
        if (group) {
          group.push(copy);
        } else {
          groups.set(name, [copy]);
        }
      }
      let at = 0;
      const part = (round % 10) / 10;
      for (const [, groups] of hexes) {
        for (const [, group] of [...groups].sort(([a], [b]) => (a < b ? -1 : 1))) {
          for (const { id } of group) {
            const { from, to } = units.get(id) as (typeof places)[number];
            const x = from.x + (to.x - from.x) * part;
            const y = from.y + (to.y - from.y) * part;
            const member = { x, y, scale: Math.hypot(part, 1) };
            for (let i = 0; i < 40; i += 4) {
              numbers[at++] = member.x;
              numbers[at++] = member.y;
              numbers[at++] = member.scale;
              numbers[at++] = i;
            }
          }
        }
      }
    };

    window.frameCost = { work: [], yardstick: [], times: [] };
    const original = window.requestAnimationFrame.bind(window);
    window.requestAnimationFrame = (callback) =>
      original((time) => {
        const before = performance.now();
        yardstick();
        const start = performance.now();
        callback(time);
        const end = performance.now();
        window.frameCost.yardstick.push(start - before);
        window.frameCost.work.push(end - start);
        window.frameCost.times.push(time);
      });
  });
}

/** Forgets the frames so far, such as those in which the browser was still compiling. */
export const forgetFrames = (page: Page) =>
  page.evaluate(() => {
    window.frameCost = { work: [], yardstick: [], times: [] };
  });

const mean = (values: number[]) => values.reduce((sum, value) => sum + value, 0) / values.length;
const part = (values: number[], share: number) =>
  [...values].sort((a, b) => a - b)[Math.floor(values.length * share)] ?? Number.NaN;

/**
 * What the frames since {@link forgetFrames} have cost. The ratio is that of the means. Frames after a new view take far
 * longer than the others, and with few frames a second they are more than half, so the median would jump.
 */
export async function frameCost(page: Page) {
  const { work, yardstick, times } = await page.evaluate(() => window.frameCost);
  const intervals = times.slice(1).map((time, i) => time - (times[i] ?? 0));
  const ratio = mean(work) / mean(yardstick);
  const [median, high, interval, longInterval] = [
    ...[part(work, 0.5), part(work, 0.95)],
    ...[part(intervals, 0.5), part(intervals, 0.95)],
  ].map((value) => value.toFixed(1));
  const report = [
    `script per frame ${ratio.toFixed(2)} times the yardstick of ${mean(yardstick).toFixed(2)} ms`,
    `median ${median} ms (95%: ${high})`,
    `frame time ${interval} ms (95%: ${longInterval})`,
    `${work.length} frames`,
    cpus()[0]?.model ?? "unknown processor",
  ].join(", ");
  return { ratio, report, frames: work.length, times };
}
