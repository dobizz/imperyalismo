// White shapes with a dark outline. Multiplying them by a nation's colour keeps the outline dark.
const SOLID =
  'fill="#fff" stroke="#1c1b22" stroke-width="2" stroke-linejoin="round" stroke-linecap="round"';
const LINE = 'fill="none" stroke="#1c1b22" stroke-width="2.5" stroke-linecap="round"';

/** A standing person, 64 by 64, facing east. Hands are near (40, 32). */
const PERSON = `<path ${SOLID} d="M24 58l3-20h-5l3-16h14l3 16h-5l3 20h-7l-1-15-2 15z"/>
<circle ${SOLID} cx="32" cy="15" r="6"/>`;

/** One silhouette per unit class in docs/design/gameplay.md, plus the spy. */
const UNITS: Record<string, string> = {
  infantry: `<path ${LINE} d="M46 60V8"/>
<path ${SOLID} d="M46 2l4 9h-8z"/>
${PERSON}
<path ${SOLID} d="M34 26h12v10q-1 7-6 9-5-2-6-9z"/>`,
  ranged: `${PERSON}
<path ${LINE} d="M44 14q14 18 0 36M44 14v36M30 32h26"/>
<path ${SOLID} d="M61 32l-7-4v8z"/>`,
  cavalry: `<path ${SOLID} d="M8 34q-4 8-2 16l3-1q0-7 3-10l2 6-3 14h5l5-14h14l5 14h5l-3-16 4-10 6 3 5-3-6-11-7-5-3 4-8 10H16q-6 0-8 3z"/>
<path ${LINE} d="M26 44l28-32"/>
<path ${SOLID} d="M23 34l2-14h9l3 12-4 2 1 9h-7z"/>
<circle ${SOLID} cx="30" cy="13" r="5"/>`,
  artillery: `<path ${SOLID} d="M8 50l20-14 6 6-22 12z"/>
<path ${SOLID} d="M16 28l38-12 4 11-36 15q-8 1-9-6-1-5 3-8z"/>
<circle ${SOLID} cx="34" cy="44" r="12"/>
<path ${LINE} d="M34 32v24M22 44h24M25.5 35.5l17 17M42.5 35.5l-17 17"/>`,
  navy: `<path ${LINE} d="M22 46V10M40 46V6"/>
<path ${SOLID} d="M13 14q14-4 20 0 3 11 0 22-10-4-20 0 4-11 0-22zM35 10q12-4 18 0 3 13 0 26-9-4-18 0 3-13 0-26z"/>
<path ${SOLID} d="M4 40l8 4h36l11-6q-2 14-10 20H16Q8 52 4 40z"/>`,
  spy: `<path ${SOLID} d="M18 58q2-24 8-34h12q6 10 8 34z"/>
<circle ${SOLID} cx="32" cy="18" r="7"/>
<path ${SOLID} d="M16 15q8-3 9-9h14q1 6 9 9-16 5-32 0z"/>
<path ${LINE} d="M32 28v28"/>`,
};

/** Things that stand on the map or mark something on it. */
const MARKERS: Record<string, string> = {
  town: `<path ${SOLID} d="M8 54V34l10-8 10 8v20zM36 54V34l10-8 10 8v20zM22 54V22l10-12 10 12v32z"/>
<path ${LINE} d="M32 54V44"/>`,
  shield: `<path ${SOLID} d="M10 8q22 8 44 0v24q-2 18-22 26Q12 50 10 32z"/>`,
};

/** What marks a fight on the map. Each has a shape of its own and only one pale colour, unlike any nation. */
const FIGHT_MARKS: Record<string, string> = {
  // An arrow to the east, from the unit that attacks to its target.
  attack: `<path fill="#fff" stroke="#1c1b22" stroke-width="4" stroke-linejoin="round" d="M4 25h30V11l26 21-26 21V39H4l7-7z"/>`,
  // Two crossed strokes where a unit was. They slant, so that they are not a cross of any faith.
  loss: `<path fill="none" stroke="#1c1b22" stroke-width="13" stroke-linecap="round" d="M15 15l34 34M49 15L15 49"/>
<path fill="none" stroke="#fff" stroke-width="7" stroke-linecap="round" d="M15 15l34 34M49 15L15 49"/>`,
  // Rays around a unit, whose figure covers the middle.
  damage: `<path fill="#ffe2a0" stroke="#1c1b22" stroke-width="2.5" stroke-linejoin="round" d="${rays(12, 30, 19)}"/>`,
  // Two wide angles that point down and out from under a unit.
  rout: `<path fill="none" stroke="#1c1b22" stroke-width="9" stroke-linecap="round" stroke-linejoin="round" d="M6 26l26 20 26-20M6 38l26 20 26-20"/>
<path fill="none" stroke="#fff" stroke-width="4.5" stroke-linecap="round" stroke-linejoin="round" d="M6 26l26 20 26-20M6 38l26 20 26-20"/>`,
};

/** A star around the middle of a shape, with its points on one circle and the corners between on another. */
function rays(count: number, outer: number, inner: number): string {
  const corners = Array.from({ length: 2 * count }, (_, i) => {
    const angle = (Math.PI * i) / count;
    const radius = i % 2 ? inner : outer;
    return `${(32 + radius * Math.sin(angle)).toFixed(1)} ${(32 - radius * Math.cos(angle)).toFixed(1)}`;
  });
  return `M${corners.join("L")}z`;
}

/** Interface icons on a grid of 24, drawn with the colour of the text around them. */
const ICONS: Record<string, string> = {
  money: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18M12 7a5 5 0 1 0 0 10 5 5 0 0 0 0-10",
  food: "M12 21V9M12 9q-4-1-4-5 4 1 4 5 0-4 4-5 0 4-4 5M12 14q-5 0-5-4 5 0 5 4 0-4 5-4 0 4-5 4M12 19q-5 0-5-4 5 0 5 4 0-4 5-4 0 4-5 4",
  goods: "M4 8l8-4 8 4v8l-8 4-8-4zM4 8l8 4 8-4M12 12v8",
  population:
    "M9 5a3 3 0 1 0 0 6 3 3 0 0 0 0-6M3 20q0-7 6-7t6 7M16 6a2.5 2.5 0 0 1 0 5M17 14q4 1 4 6",
  trade: "M4 8h14M14 4l4 4-4 4M20 16H6M10 12l-4 4 4 4",
  diplomacy:
    "M5 3h11v14H5zM8 7h5M8 10h5M16 13a3 3 0 1 0 0 6 3 3 0 0 0 0-6M14.5 18.5L14 22l2-1 2 1-.5-3.5",
  research: "M12 6q-4-3-9-2v14q5-1 9 2 4-3 9-2V4q-5-1-9 2zM12 6v14",
  army: "M5 3l12 14M19 3L7 17M4 15l5 5M20 15l-5 5",
  navy: "M12 7v14M12 3a2 2 0 1 0 0 4 2 2 0 0 0 0-4M8 10h8M4 14q1 7 8 7t8-7",
  map: "M3 6l6-2 6 2 6-2v14l-6 2-6-2-6 2zM9 4v14M15 6v14",
  alert: "M12 4l9 16H3zM12 10v5M12 17.5v.2",
  settings:
    "M4 7h9M17 7h3M4 17h3M11 17h9M15 5a2 2 0 1 0 0 4 2 2 0 0 0 0-4M9 15a2 2 0 1 0 0 4 2 2 0 0 0 0-4",
  "sound-on": "M4 9v6h4l5 4V5L8 9zM16 9q2 3 0 6M19 6q4 6 0 12",
  "sound-off": "M4 9v6h4l5 4V5L8 9zM16 9l5 6M21 9l-5 6",
};

/**
 * A colour for each of the 16 seats of a match, as near to those of heraldry as they can be and still be told apart with
 * each kind of colour blindness. nationColours.test.ts measures that. Nobody has to know them: each seat has a letter too.
 */
export const HERALDIC_COLOURS = {
  gules: "#a72d26",
  azure: "#184bc1",
  vert: "#328768",
  or: "#eed144",
  purpure: "#722486",
  tenne: "#b85c1b",
  sable: "#432d4d",
  argent: "#d9eae3",
  bleu_celeste: "#26c4f2",
  rose: "#f290c0",
  sanguine: "#661a15",
  murrey: "#894f8f",
  cendree: "#7e84ab",
  olive: "#a49a28",
  sea_green: "#2cab7f",
  buff: "#bcbf7c",
};

export function sprites(): Map<string, string> {
  const files = new Map<string, string>();
  const shape = (body: string) =>
    `<svg xmlns="http://www.w3.org/2000/svg" width="128" height="128" viewBox="0 0 64 64">
${body}
</svg>
`;
  for (const [name, body] of Object.entries(UNITS)) {
    files.set(`sprites/unit-${name}-idle.svg`, shape(body));
  }
  for (const [name, body] of Object.entries(MARKERS)) {
    files.set(`sprites/${name}.svg`, shape(body));
  }
  for (const [name, body] of Object.entries(FIGHT_MARKS)) {
    files.set(`sprites/effect-${name}.svg`, shape(body));
  }
  for (const [name, path] of Object.entries(ICONS)) {
    files.set(
      `icons/${name}.svg`,
      `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
<path d="${path}"/>
</svg>
`,
    );
  }
  files.set("sprites/heraldic-colours.json", `${JSON.stringify(HERALDIC_COLOURS, null, 2)}\n`);
  return files;
}
