/** The size of a tile in pixels: the box around a hex with a point at the top. */
export const TILE_WIDTH = 128;
export const TILE_HEIGHT = 148;

const DARK =
  'fill="none" stroke="#000" stroke-opacity=".28" stroke-width="3" stroke-linecap="round"';
const LIGHT =
  'fill="none" stroke="#fff" stroke-opacity=".3" stroke-width="3" stroke-linecap="round"';

/** Repeats a path at each point. */
function scatter(path: string, style: string, points: readonly (readonly [number, number])[]) {
  return points
    .map(([x, y]) => `<path transform="translate(${x} ${y})" ${style} d="${path}"/>`)
    .join("\n");
}

const FIVE = [
  [64, 34],
  [34, 62],
  [94, 62],
  [48, 104],
  [84, 108],
] as const;
const WAVE = "M-12 0q6-6 12 0t12 0";
const SOLID_DARK = 'fill="#000" fill-opacity=".22"';

/** The flat colour of each terrain and the marks on it. */
const TILES: Record<string, readonly [colour: string, marks: string]> = {
  unknown: ["#2b2a33", ""],
  plains: ["#a9b665", scatter("M-7 0l2-8M0 0v-10M7 0l-2-8", DARK, FIVE)],
  farmland: [
    "#dcc25a",
    scatter("M-14-7h28M-14 0h28M-14 7h28", DARK, [
      [64, 34],
      [36, 74],
      [92, 74],
      [64, 114],
    ]),
  ],
  forest: ["#4f7f47", scatter("M0-14l10 18h-20zM0 4v6", SOLID_DARK, FIVE)],
  jungle: ["#23604f", scatter("M0 10v-12M0-2q-10-8-14 2M0-2q10-8 14 2M0-2q0-10-6-12", LIGHT, FIVE)],
  hills: ["#a5834f", scatter("M-16 6q16-26 32 0", DARK, FIVE)],
  mountains: [
    "#87827f",
    scatter("M-20 14l20-34 20 34zM0-20l7 12-7 5-7-5z", SOLID_DARK, [
      [64, 40],
      [36, 84],
      [92, 84],
      [64, 122],
    ]),
  ],
  desert: ["#ecd9a4", scatter("M-14 2q8-9 14 0q6-7 14 0", DARK, FIVE)],
  tundra: ["#d3dde0", scatter("M-8 0h16M-4-7l8 14M4-7l-8 14", DARK, FIVE)],
  swamp: ["#66705a", scatter("M-10 6h20M-5 6v-12M0 6v-16M5 6v-12", LIGHT, FIVE)],
  coast: ["#74b4c9", scatter(WAVE, LIGHT, FIVE)],
  ocean: ["#2f6690", scatter(WAVE, LIGHT, [FIVE[0], FIVE[3]])],
};

/** One SVG per terrain. The game cuts the hex out, so the colour fills the whole box. */
export function tiles(): Map<string, string> {
  const files = new Map<string, string>();
  for (const [terrain, [colour, marks]] of Object.entries(TILES)) {
    files.set(
      `tiles/${terrain}.svg`,
      `<svg xmlns="http://www.w3.org/2000/svg" width="${TILE_WIDTH}" height="${TILE_HEIGHT}">
<rect width="100%" height="100%" fill="${colour}"/>
${marks}${marks && "\n"}</svg>
`,
    );
  }
  return files;
}
