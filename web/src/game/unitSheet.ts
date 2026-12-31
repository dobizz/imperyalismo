// Puts everything that units are drawn with on one canvas, because the graphics card draws them all
// from one texture. A unit is a plate in the colour of its owner, and on it the shape of its class.

import { KINDS, MORE, PLAIN } from "./figures";
import { SEATS, seatLetter } from "./heraldry";

/** Powers of two, for the smaller copies that zooming out needs. */
export const UNIT_SHEET = { width: 1024, height: 512 };
const CELL = 96;
const PER_ROW = Math.floor(UNIT_SHEET.width / CELL);
/** Pixels of the sheet for a figure of size 1. The rest of a cell keeps neighbours apart. */
export const FIGURE_PIXELS = 84;

/** The plate under the shape of a unit. It is white, for the colour of the owner. */
export const PLATE_FRAME = 0;
/** What replaces a figure when it would be too small to recognise. */
export const DOT_FRAME = 1;
export const OWN_DOT_FRAME = 2;
/** The shapes of all kinds, first those for foreign units, then the player's own with a rim. */
const KIND_FRAMES = 3;
const BADGE_FRAMES = KIND_FRAMES + 2 * KINDS;
/** The number on a figure of several units goes up to this, and then says "99+". */
const HIGHEST = 99;
/** The letters of the seats come after the numbers. */
const LETTER_FRAMES = BADGE_FRAMES + HIGHEST;
export const FRAME_COUNT = LETTER_FRAMES + SEATS;

export const BADGE = { width: 34, height: 24 };
/** As high as a number, so that both can be drawn at one scale. */
export const LETTER = { width: 24, height: 24 };
const BADGE_CELL = { width: 40, height: 32 };
const BADGES_TOP = CELL * Math.ceil(BADGE_FRAMES / PER_ROW) + 8;
const BADGES_PER_ROW = Math.floor(UNIT_SHEET.width / BADGE_CELL.width);

const DARK = "#1c1b22";
const LIGHT = "#fff3cf";

export const kindFrame = (kind: number, own: boolean) => KIND_FRAMES + kind + (own ? KINDS : 0);
/** The frame for a number of units, which must be more than one. */
export const badgeFrame = (count: number) => BADGE_FRAMES + Math.min(count, HIGHEST + 1) - 2;

/** The frame for the letter of a seat, from 1 to SEATS. */
export const letterFrame = (seat: number) => LETTER_FRAMES + seat - 1;

/** The middle of a cell. Everything but a badge is drawn around it. */
const cellCentre = (frame: number) => ({
  x: ((frame % PER_ROW) + 0.5) * CELL,
  y: (Math.floor(frame / PER_ROW) + 0.5) * CELL,
});

export function unitFrame(frame: number) {
  const badge = frame - BADGE_FRAMES;
  if (badge < 0) {
    // Only the part of the cell that is drawn, because empty pixels cost as much as others.
    const isDot = frame === DOT_FRAME || frame === OWN_DOT_FRAME;
    const isOwn = frame >= KIND_FRAMES + KINDS;
    const width = isDot ? 88 : isOwn ? 80 : 70;
    const height = isDot || isOwn ? 90 : 80;
    const { x, y } = cellCentre(frame);
    return { x: x - width / 2, y: y - height / 2, width, height };
  }
  return {
    x: (badge % BADGES_PER_ROW) * BADGE_CELL.width + 3,
    y: BADGES_TOP + Math.floor(badge / BADGES_PER_ROW) * BADGE_CELL.height,
    ...(frame < LETTER_FRAMES ? BADGE : LETTER),
  };
}

/** Draws the sheet from the image of the shield, and those of the classes in the order of SPRITES. */
export function drawUnitSheet(
  ctx: CanvasRenderingContext2D,
  shield: CanvasImageSource,
  sprites: readonly CanvasImageSource[],
): void {
  /** Draws an image around the middle of a cell. The shield is a little below that of its image. */
  const draw = (image: CanvasImageSource, frame: number, size: number, up = 0) => {
    const { x, y } = cellCentre(frame);
    ctx.drawImage(image, x - size / 2, y - size / 2 - up, size, size);
  };
  const circle = (frame: number, radius: number, colour: string) => {
    const { x, y } = cellCentre(frame);
    ctx.fillStyle = colour;
    ctx.beginPath();
    ctx.arc(x, y, radius, 0, 2 * Math.PI);
    ctx.fill();
  };

  // The shield fills three quarters of its image.
  const plate = (FIGURE_PIXELS * 4) / 3 - 16;
  draw(shield, PLATE_FRAME, plate, 1);
  circle(DOT_FRAME, 40, DARK);
  circle(DOT_FRAME, 32, "#fff");
  circle(OWN_DOT_FRAME, 42, DARK);
  circle(OWN_DOT_FRAME, 37, "#fff");
  circle(OWN_DOT_FRAME, 25, DARK);
  circle(OWN_DOT_FRAME, 19, "#fff");

  for (let kind = 0; kind < KINDS; kind++) {
    for (const own of [false, true]) {
      const frame = kindFrame(kind, own);
      if (own) {
        // A light rim around the plate, whatever the shape of the shield is.
        const { x, y, width, height } = unitFrame(frame);
        ctx.save();
        ctx.beginPath();
        ctx.rect(x, y, width, height);
        ctx.clip();
        draw(shield, frame, plate + 16, 1);
        ctx.globalCompositeOperation = "source-atop";
        ctx.fillStyle = LIGHT;
        ctx.fillRect(x, y, width, height);
        ctx.globalCompositeOperation = "destination-out";
        draw(shield, frame, plate - 4, 1);
        ctx.restore();
      }
      if (kind < PLAIN) {
        draw(sprites[kind] as CanvasImageSource, frame, FIGURE_PIXELS * 0.66, 4);
      } else if (kind === MORE) {
        const { x, y } = cellCentre(frame);
        ctx.fillStyle = DARK;
        for (const dx of [-15, 0, 15]) {
          ctx.fillRect(x + dx - 4, y - 8, 8, 8);
        }
      }
    }
  }

  ctx.font = "bold 20px Georgia, 'Times New Roman', serif";
  ctx.textAlign = "center";
  ctx.textBaseline = "middle";
  for (let count = 2; count <= HIGHEST + 1; count++) {
    const { x, y, width, height } = unitFrame(badgeFrame(count));
    ctx.fillStyle = DARK;
    ctx.fillRect(x, y, width, height);
    ctx.fillStyle = LIGHT;
    const text = count > HIGHEST ? `${HIGHEST}+` : `${count}`;
    ctx.fillText(text, x + width / 2, y + height / 2 + 1, width - 2);
  }
  for (let seat = 1; seat <= SEATS; seat++) {
    const { x, y, width, height } = unitFrame(letterFrame(seat));
    // The other way round than a number, so that nobody takes one for the other.
    ctx.fillStyle = DARK;
    ctx.fillRect(x, y, width, height);
    ctx.fillStyle = LIGHT;
    ctx.fillRect(x + 1.5, y + 1.5, width - 3, height - 3);
    ctx.fillStyle = DARK;
    ctx.fillText(seatLetter(seat) as string, x + width / 2, y + height / 2 + 1);
  }
}
