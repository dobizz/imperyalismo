import type { Scene } from "phaser";
import { expect, test, vi } from "vitest";
import { hexCentre } from "./hex";
import { OverlayLayer } from "./OverlayLayer";
import { OVERLAY_FRAME } from "./tileSheet";
import { hexIndex } from "./worldMap";

test("puts a hex of each look where the hex is, and hides when there are none", () => {
  const members: object[] = [];
  const layer = {
    setDepth: vi.fn(() => layer),
    setVisible: vi.fn(() => layer),
    resize: vi.fn(() => {
      members.length = 0;
    }),
    addMember: (member: object) => members.push(member),
  };
  const spriteGPULayer = vi.fn(() => layer);
  const scene = { add: { spriteGPULayer } } as unknown as Scene;
  const overlay = new OverlayLayer(scene, "sheet", 15);
  overlay.show([]);
  expect(spriteGPULayer).not.toHaveBeenCalled();

  overlay.show([{ look: 1, hexes: [0] }]);
  expect(layer.setDepth).toHaveBeenCalledWith(15);

  overlay.show([
    { look: 0, hexes: [hexIndex(3, 4)] },
    { look: 3, hexes: [hexIndex(0, 1), hexIndex(359, 1)] },
  ]);
  expect(layer.resize).toHaveBeenLastCalledWith(3, true);
  expect(layer.setVisible).toHaveBeenLastCalledWith(true);
  expect(members).toEqual(
    [
      [3, 4, 0],
      [0, 1, 3],
      [359, 1, 3],
    ].map(([col = 0, row = 0, look = 0]) => ({
      ...hexCentre(col, row),
      ...{ scaleX: 0.5, scaleY: 0.5, frame: OVERLAY_FRAME + look },
    })),
  );

  overlay.show([]);
  expect(members).toEqual([]);
  expect(layer.setVisible).toHaveBeenLastCalledWith(false);
});
