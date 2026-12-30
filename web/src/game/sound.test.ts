import { afterEach, beforeEach, describe, expect, type MockInstance, test, vi } from "vitest";
import { COMBAT_GAPS, COMBAT_VOICES, type CombatSound, SoundPlayer } from "./sound";

const files = {
  "music.court": "court.wav",
  "music.voyage": "voyage.wav",
  "sound.ui.click": "click.wav",
  "sound.combat.shot": "shot.wav",
  "sound.combat.melee": "melee.wav",
  "sound.combat.cannon": "cannon.wav",
  "sound.combat.hit": "hit.wav",
  "sound.combat.rout": "rout.wav",
};

/** Plays the browser: which files exist, and what was played where. */
let missing: Set<string>;
let contexts: FakeContext[];
let played: FakeSource[];
let browserAllows: boolean;
/** Holds back the files while it is set. */
let gate: Promise<void> | undefined;

class FakeSource {
  buffer?: string;
  loop = false;
  target?: { gain: { value: number } };
  started = false;
  stopped = false;
  onended?: () => void;
  connect(target: { gain: { value: number } }) {
    this.target = target;
  }
  start() {
    this.started = true;
    played.push(this);
  }
  stop() {
    this.stopped = true;
  }
}

class FakeContext {
  state = "suspended";
  destination = {};
  constructor() {
    contexts.push(this);
  }
  createGain = () => ({ gain: { value: 1 }, connect: () => {} });
  createBufferSource = () => new FakeSource();
  resume = vi.fn(async () => {
    if (!browserAllows) {
      throw new Error("not allowed");
    }
    this.state = "running";
  });
  decodeAudioData = async (bytes: ArrayBuffer) => new TextDecoder().decode(bytes);
}

const fetchFile = vi.fn(async (url: string) => {
  await gate;
  const name = url.split("/").at(-1) ?? "";
  if (missing.has(name)) {
    return new Response(null, { status: 404 });
  }
  return name === "manifest.json" ? Response.json(files) : new Response(name);
});
let warn: MockInstance;

beforeEach(() => {
  missing = new Set();
  contexts = [];
  played = [];
  browserAllows = true;
  gate = undefined;
  fetchFile.mockClear();
  warn = vi.spyOn(console, "warn").mockImplementation(() => {});
  vi.stubGlobal("AudioContext", FakeContext);
  vi.stubGlobal("fetch", fetchFile);
  window.localStorage.clear();
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const gesture = () => window.dispatchEvent(new Event("pointerdown"));
const settle = () => new Promise((resolve) => setTimeout(resolve, 5));
const names = () => played.map((source) => source.buffer);

/** Returns a player that the browser already allows to make sound. */
async function awake() {
  const player = new SoundPlayer();
  player.playMusic(undefined);
  gesture();
  await settle();
  return player;
}

test("music waits for the first gesture, and earlier effects are dropped", async () => {
  const player = new SoundPlayer();
  player.playMusic("music.voyage");
  player.playInterface("sound.ui.click");
  await settle();
  expect(contexts).toHaveLength(0);
  gesture();
  await settle();
  expect(names()).toEqual(["voyage.wav"]);
  expect(played[0]?.loop).toBe(true);
  expect(played[0]?.target?.gain.value).toBe(0.5);
  player.playInterface("sound.ui.click");
  await settle();
  expect(names()).toEqual(["voyage.wav", "click.wav"]);
  expect(played[1]).toMatchObject({ loop: false, target: { gain: { value: 0.8 } } });
  expect(contexts).toHaveLength(1);
});

test("starts at once when the player has already used the page", async () => {
  vi.stubGlobal("navigator", { userActivation: { hasBeenActive: true } });
  new SoundPlayer().playMusic("music.voyage");
  await settle();
  expect(names()).toEqual(["voyage.wav"]);
});

test("tries again at the next gesture while the browser refuses", async () => {
  browserAllows = false;
  const player = await awake();
  player.playInterface("sound.ui.click");
  await settle();
  expect(played).toEqual([]);
  browserAllows = true;
  gesture();
  await settle();
  player.playInterface("sound.ui.click");
  await settle();
  expect(names()).toEqual(["click.wav"]);
});

test("changes and stops the music", async () => {
  const player = await awake();
  player.playMusic("music.voyage");
  player.playMusic("music.voyage");
  await settle();
  player.playMusic("music.court");
  await settle();
  expect(names()).toEqual(["voyage.wav", "court.wav"]);
  expect(played.map((source) => source.stopped)).toEqual([true, false]);
  player.playMusic(undefined);
  expect(played[1]?.stopped).toBe(true);
});

test("music that is no longer wanted when it has loaded stays silent", async () => {
  const player = await awake();
  let open = () => {};
  gate = new Promise((resolve) => {
    open = resolve;
  });
  player.playMusic("music.voyage");
  player.playMusic(undefined);
  open();
  await settle();
  expect(played).toEqual([]);
});

test("mute and volume act at once and survive a reload", async () => {
  const player = await awake();
  player.playMusic("music.voyage");
  await settle();
  const heard = vi.fn();
  const stop = player.subscribe(heard);
  player.change({ music: 0.25 });
  expect(played[0]?.target?.gain.value).toBe(0.25);
  player.change({ muted: true });
  expect(played[0]?.target?.gain.value).toBe(0);
  expect(heard).toHaveBeenCalledTimes(2);
  stop();

  // A reload makes a new player, which reads what the old one saved.
  const next = await awake();
  expect(next.settings).toEqual({ muted: true, music: 0.25, effects: 0.8 });
  next.playInterface("sound.ui.click");
  await settle();
  expect(names()).toEqual(["voyage.wav"]);
  next.change({ muted: false });
  expect(heard).toHaveBeenCalledTimes(2);
  next.playInterface("sound.ui.click");
  await settle();
  expect(names()).toEqual(["voyage.wav", "click.wav"]);
});

test("an event that the view does not contain makes no sound", async () => {
  const player = await awake();
  const shown = new Set(["unit-1"]);
  expect(player.playEvent("sound.combat.shot", "unit-2", shown)).toBe(false);
  await settle();
  expect(played).toEqual([]);
  // Not even a request, which would be seen in the browser's tools.
  expect(fetchFile).not.toHaveBeenCalled();
  expect(player.playEvent("sound.combat.shot", "unit-1", shown)).toBe(true);
  await settle();
  expect(names()).toEqual(["shot.wav"]);
});

describe("the sounds of a fight", () => {
  const all = Object.keys(COMBAT_GAPS) as CombatSound[];
  const shown = new Set(Array.from({ length: 200 }, (_, i) => i));
  /** 200 units make every sound at once. Returns how many were played. */
  const battle = async (player: SoundPlayer) => {
    const before = played.length;
    for (const unit of shown) {
      for (const name of all) {
        player.playEvent(name, unit, shown);
      }
    }
    await settle();
    return played.length - before;
  };

  test("are few, however many units fight", async () => {
    const now = vi.spyOn(performance, "now").mockReturnValue(10_000);
    const player = await awake();
    expect(await battle(player)).toBe(COMBAT_VOICES);
    expect(new Set(names()).size).toBe(COMBAT_VOICES);
    // Those that play have the voices, however long it takes.
    now.mockReturnValue(20_000);
    expect(await battle(player)).toBe(0);
    for (const source of played) {
      source.onended?.();
    }
    expect(await battle(player)).toBe(COMBAT_VOICES);
    for (const source of played.slice(COMBAT_VOICES)) {
      source.onended?.();
    }
    // The gaps last, also when all is quiet. Only the kind that found no voice before may play.
    expect(await battle(player)).toBe(1);
    // The interface does not wait for them.
    player.playInterface("sound.ui.click");
    await settle();
    expect(names().at(-1)).toBe("click.wav");
  });

  test("take no voice while they are muted, or when a file is missing", async () => {
    const now = vi.spyOn(performance, "now").mockReturnValue(10_000);
    const player = await awake();
    player.change({ muted: true });
    expect(await battle(player)).toBe(0);
    player.change({ muted: false });
    for (const name of all) {
      missing.add(files[name]);
    }
    expect(await battle(player)).toBe(0);
    missing.clear();
    now.mockReturnValue(20_000);
    expect(await battle(player)).toBe(COMBAT_VOICES);
  });
});

test.each(["manifest.json", "click.wav"])("goes on without %s and tries again", async (file) => {
  const player = await awake();
  missing.add(file);
  player.playInterface("sound.ui.click");
  await settle();
  expect(warn).toHaveBeenCalledOnce();
  missing.clear();
  player.playInterface("sound.ui.click");
  player.playInterface("sound.ui.click");
  await settle();
  expect(names()).toEqual(["click.wav", "click.wav"]);
  const loads = fetchFile.mock.calls.filter(([url]) => url.endsWith("click.wav"));
  expect(loads).toHaveLength(file === "click.wav" ? 2 : 1);
});

test("music that could not load can be asked for again", async () => {
  const player = await awake();
  missing.add("voyage.wav");
  player.playMusic("music.voyage");
  await settle();
  missing.clear();
  player.playMusic("music.voyage");
  await settle();
  expect(names()).toEqual(["voyage.wav"]);
  // A failure of music that has been replaced changes nothing.
  missing.add("court.wav");
  player.playMusic("music.court");
  player.playMusic(undefined);
  await settle();
  expect(warn).toHaveBeenCalledTimes(2);
  expect(names()).toEqual(["voyage.wav"]);
});

test.each(["{", "null", '{"muted":"yes","music":2,"effects":"loud"}'])(
  "ignores saved settings that make no sense: %s",
  (saved) => {
    window.localStorage.setItem("imperyalismo.sound", saved);
    expect(new SoundPlayer().settings).toEqual({ muted: false, music: 0.5, effects: 0.8 });
  },
);

test("works in a browser that refuses storage", () => {
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw new Error("refused");
  });
  const player = new SoundPlayer();
  player.change({ muted: true });
  expect(player.settings.muted).toBe(true);
});
