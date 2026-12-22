import { beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "./bridge";
import type { MapScene } from "./MapScene";
import { startGame } from "./startGame";

interface FakeConfig {
  parent: HTMLElement;
  scene: MapScene;
}

// jsdom has no canvas. The browser tests run the real Phaser.
const games = vi.hoisted(() => [] as { config: FakeConfig; destroy: ReturnType<typeof vi.fn> }[]);

vi.mock("phaser", () => ({
  AUTO: 0,
  Scale: { RESIZE: 5 },
  Scene: class {
    input = { enabled: true };
  },
  Game: class {
    destroy = vi.fn();
    constructor(readonly config: FakeConfig) {
      games.push(this);
    }
  },
}));

beforeEach(() => {
  games.length = 0;
});

function start() {
  const parent = document.createElement("div");
  const bridge = new EventBridge();
  const controller = new AbortController();
  const onReady = vi.fn();
  bridge.on("ready", onReady, new AbortController().signal);
  startGame(parent, bridge, controller.signal);
  const [game] = games;
  if (!game) {
    throw new Error("no game was created");
  }
  return { parent, bridge, controller, onReady, game };
}

test("runs in the parent and destroys the game and its canvas on abort", () => {
  const { parent, controller, game } = start();
  expect(game.config.parent).toBe(parent);
  expect(game.destroy).not.toHaveBeenCalled();
  controller.abort();
  expect(game.destroy.mock.calls).toEqual([[true]]);
});

test("the scene reports that it is ready, then follows inputEnabled until abort", () => {
  const { bridge, controller, onReady, game } = start();
  const { scene } = game.config;
  expect(onReady).not.toHaveBeenCalled();
  scene.create();
  expect(onReady).toHaveBeenCalledOnce();

  bridge.emit("inputEnabled", false);
  expect(scene.input.enabled).toBe(false);
  bridge.emit("inputEnabled", true);
  expect(scene.input.enabled).toBe(true);

  controller.abort();
  bridge.emit("inputEnabled", false);
  expect(scene.input.enabled).toBe(true);
});

test("a scene that starts after the abort stays silent", () => {
  const { controller, onReady, game } = start();
  controller.abort();
  game.config.scene.create();
  expect(onReady).not.toHaveBeenCalled();
});
