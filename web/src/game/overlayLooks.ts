// How the map colours provinces on request. The legend of the panel draws the same marks, so that both look
// alike. The steps differ in lightness and in pattern, so they can be told apart without seeing colours.
import { HEX_WIDTH } from "./hex";

/** The three steps from best to worst, and the province that is chosen. */
export type OverlayLook = 0 | 1 | 2 | 3;
export const CHOSEN_LOOK = 3;

/** Hexes to colour in one way, as indexes. */
export interface OverlayArea {
  readonly look: OverlayLook;
  readonly hexes: readonly number[];
}

/** How much of the colour covers the map. */
export const OVERLAY_ALPHA = 0.66;

/** A dot, or a line with a width, on a hex whose middle is at 0, 0, in pixels of the world at zoom 1. */
export type Mark =
  | { readonly x: number; readonly y: number; readonly radius: number }
  | { readonly from: [number, number]; readonly to: [number, number]; readonly width: number };

export interface Look {
  readonly fill: string;
  readonly ink: string;
  readonly marks: readonly Mark[];
}

const R = HEX_WIDTH / 2;

const dots: Mark[] = [
  [0, 0],
  [-16, -9],
  [16, -9],
  [-16, 9],
  [16, 9],
  [0, -22],
  [0, 22],
].map(([x = 0, y = 0]) => ({ x, y, radius: 4.5 }));

/** Lines that run through the middle and beside it, to be cut off at the edge of the hex. */
const lines = (across: (at: number) => [[number, number], [number, number]], width: number) =>
  [-32, -16, 0, 16, 32].map((at): Mark => {
    const [from, to] = across(at);
    return { from, to, width };
  });

export const OVERLAY_LOOKS: readonly Look[] = [
  { fill: "#f4ffe9", ink: "#000000", marks: [] },
  { fill: "#ee8a2c", ink: "#3b1d00", marks: dots },
  {
    fill: "#5c1650",
    ink: "#ffffff",
    marks: [
      ...lines(
        (at) => [
          [at - R, -R],
          [at + R, R],
        ],
        3,
      ),
      ...lines(
        (at) => [
          [at - R, R],
          [at + R, -R],
        ],
        3,
      ),
    ],
  },
  {
    fill: "#35c6e0",
    ink: "#08264a",
    marks: lines(
      (at) => [
        [-R, at * 0.75],
        [R, at * 0.75],
      ],
      5,
    ),
  },
];
