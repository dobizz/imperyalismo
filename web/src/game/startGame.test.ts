import { expect, test, vi } from "vitest";
import { EventBridge } from "./bridge";
import { startGame } from "./startGame";

interface FakeConfig {
  parent: HTMLElement;
  scene: unknown;
}

// jsdom has no canvas. The browser tests run the real Phaser.
const games = vi.hoisted(() => [] as { config: FakeConfig; destroy: ReturnType<typeof vi.fn> }[]);

vi.mock("phaser", () => ({
  WEBGL: 2,
  Scale: { RESIZE: 5 },
  Scene: class {},
  Game: class {
    destroy = vi.fn();
    constructor(readonly config: FakeConfig) {
      games.push(this);
    }
  },
}));

test("runs the map in the parent and destroys the game and its canvas on abort", () => {
  const parent = document.createElement("div");
  const controller = new AbortController();
  startGame(parent, new EventBridge(), async () => {}, controller.signal);
  const [game] = games;
  expect(game?.config.parent).toBe(parent);
  expect(game?.config.scene).toBeTruthy();
  expect(game?.destroy).not.toHaveBeenCalled();
  controller.abort();
  expect(game?.destroy.mock.calls).toEqual([[true]]);
});
