import type { Colour } from "./tileSheet";

/** The file with a colour for each seat, by its name. */
export type Heraldry = Readonly<Record<string, string>>;

/** For a nation that no seat plays. */
const NEUTRAL: Colour = [201, 191, 168];

/** Returns the colour of each nation by its number, which is that of its seat. */
export function nationColours(file: Heraldry): (owner: number) => Colour {
  const colours = Object.values(file).map((hex): Colour => {
    const value = Number.parseInt(hex.slice(1), 16);
    return [value >> 16, (value >> 8) & 255, value & 255];
  });
  return (owner) => colours[owner - 1] ?? NEUTRAL;
}

/** A colour as one number, as Phaser takes it. */
export const tint = ([red, green, blue]: Colour): number => (red << 16) | (green << 8) | blue;
