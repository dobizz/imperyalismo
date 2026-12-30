import { type AssetName, assetUrl, MANIFEST_URL, type Manifest } from "./assets";
import { SoundLimit } from "./soundLimit";

export type MusicName = Extract<AssetName, `music.${string}`>;
/** Sounds that answer the player's own click. They tell nothing about the match. */
export type InterfaceSound = Extract<AssetName, `sound.ui.${string}`>;
/** Sounds of something that happens in the match. */
export type EventSound = Exclude<Extract<AssetName, `sound.${string}`>, InterfaceSound>;

/** Sounds of fights, which can come from hundreds of units at once. */
export type CombatSound = Extract<EventSound, `sound.combat.${string}`>;

/**
 * The least time between two sounds of a kind, in milliseconds. A round of combat lasts a second, so a long
 * fight is heard now and then and not as a constant noise.
 */
export const COMBAT_GAPS: Readonly<Record<CombatSound, number>> = {
  "sound.combat.melee": 700,
  "sound.combat.shot": 700,
  "sound.combat.cannon": 900,
  "sound.combat.hit": 900,
  "sound.combat.rout": 1500,
};
/** How many sounds of fights play at the same time, of all kinds together. */
export const COMBAT_VOICES = 4;

const isCombat = (name: AssetName): name is CombatSound => name in COMBAT_GAPS;

export interface SoundSettings {
  readonly muted: boolean;
  /** From 0 to 1. */
  readonly music: number;
  /** From 0 to 1. */
  readonly effects: number;
}

const KEY = "imperyalismo.sound";
const DEFAULTS: SoundSettings = { muted: false, music: 0.5, effects: 0.8 };
// What browsers accept as the player's permission to make sound.
const GESTURES = ["pointerdown", "pointerup", "keydown"] as const;

/** Everything that exists while sound can be heard. */
interface Output {
  context: AudioContext;
  music: GainNode;
  effects: GainNode;
}

/**
 * Plays music and effects by logical name. Browsers allow sound only after the player has clicked or
 * pressed a key: music that was asked for earlier starts then, and earlier effects are dropped,
 * because they would come too late.
 */
export class SoundPlayer {
  #settings = readSettings();
  readonly #listeners = new Set<() => void>();
  #output?: Output;
  #waitsForGesture = false;
  #manifest?: Promise<Manifest>;
  readonly #files = new Map<AssetName, Promise<AudioBuffer>>();
  readonly #combat = new SoundLimit(COMBAT_GAPS, COMBAT_VOICES);
  #wanted?: MusicName;
  #playing?: { name: MusicName; source?: AudioBufferSourceNode };

  /** The current settings. The object is replaced when they change. */
  get settings(): SoundSettings {
    return this.#settings;
  }

  /** Changes some settings and saves them in this browser. */
  change(settings: Partial<SoundSettings>): void {
    this.#settings = { ...this.#settings, ...settings };
    try {
      window.localStorage.setItem(KEY, JSON.stringify(this.#settings));
    } catch {
      // The browser refuses storage, so the settings last until the page closes.
    }
    this.#applyVolume();
    for (const listener of this.#listeners) {
      listener();
    }
  }

  /** Calls the listener after each change of the settings, until the returned function is called. */
  readonly subscribe = (listener: () => void): (() => void) => {
    this.#listeners.add(listener);
    return () => this.#listeners.delete(listener);
  };

  /** Loops this music in place of any other, or stops it. */
  playMusic(name: MusicName | undefined): void {
    this.#wanted = name;
    this.#prepare();
    this.#followMusic();
  }

  /** Plays the answer to a click of the player. */
  playInterface(name: InterfaceSound): void {
    this.#playEffect(name);
  }

  /**
   * Plays the sound of something in the match, if the player can see it. `source` is what makes the
   * sound, such as a unit or a notice, and `shown` holds everything of that kind in the newest view
   * from the server. A source that is not in it makes no sound, so that nothing hidden can be heard.
   * Returns whether the player may hear it.
   */
  playEvent<Source>(
    name: EventSound,
    source: Source,
    shown: { has(source: Source): boolean },
  ): boolean {
    if (!shown.has(source)) {
      return false;
    }
    this.#playEffect(name);
    return true;
  }

  #playEffect(name: AssetName): void {
    this.#prepare();
    const output = this.#output;
    if (output?.context.state !== "running" || this.#settings.muted) {
      return;
    }
    const limited = isCombat(name);
    if (limited && !this.#combat.take(name, performance.now())) {
      return;
    }
    this.#load(output.context, name).then(
      (buffer) => {
        const source = start(output, buffer, output.effects);
        if (limited) {
          source.onended = () => this.#combat.release();
        }
      },
      (error) => {
        if (limited) {
          this.#combat.release();
        }
        warn(error);
      },
    );
  }

  /** Opens the sound output now if the browser allows it, and otherwise at the next gesture. */
  #prepare(): void {
    if (!this.#waitsForGesture) {
      this.#waitsForGesture = true;
      // They stay, because a phone call or another app may take the sound away again. Capturing
      // hears the gesture before anything on the page can keep it to itself.
      for (const gesture of GESTURES) {
        window.addEventListener(gesture, this.#wake, { capture: true });
      }
    }
    // Trying without permission would only write a warning to the console.
    if (navigator.userActivation?.hasBeenActive) {
      this.#wake();
    }
  }

  readonly #wake = (): void => {
    if (!this.#output) {
      const context = new AudioContext();
      const gain = () => {
        const node = context.createGain();
        node.connect(context.destination);
        return node;
      };
      this.#output = { context, music: gain(), effects: gain() };
      this.#applyVolume();
      this.#followMusic();
    }
    const { context } = this.#output;
    if (context.state !== "running") {
      // If the browser refuses, the next gesture tries again.
      context.resume().catch(() => {});
    }
  };

  #applyVolume(): void {
    const { muted, music, effects } = this.#settings;
    if (this.#output) {
      this.#output.music.gain.value = muted ? 0 : music;
      this.#output.effects.gain.value = muted ? 0 : effects;
    }
  }

  /** Makes the music that plays the one that is wanted. */
  #followMusic(): void {
    const output = this.#output;
    const name = this.#wanted;
    if (!output || this.#playing?.name === name) {
      return;
    }
    this.#playing?.source?.stop();
    this.#playing = undefined;
    if (!name) {
      return;
    }
    const playing: { name: MusicName; source?: AudioBufferSourceNode } = { name };
    this.#playing = playing;
    this.#load(output.context, name).then(
      (buffer) => {
        // Something else may be wanted by now.
        if (this.#playing === playing) {
          playing.source = start(output, buffer, output.music, true);
        }
      },
      (error) => {
        if (this.#playing === playing) {
          this.#playing = undefined; // So that asking again tries again.
        }
        warn(error);
      },
    );
  }

  /** Loads each file once. One that failed is tried again the next time. */
  #load(context: AudioContext, name: AssetName): Promise<AudioBuffer> {
    let file = this.#files.get(name);
    if (!file) {
      file = this.#fetch(context, name);
      this.#files.set(name, file);
      file.catch(() => this.#files.delete(name));
    }
    return file;
  }

  async #fetch(context: AudioContext, name: AssetName): Promise<AudioBuffer> {
    this.#manifest ??= read(MANIFEST_URL).then((response) => response.json());
    const files = await this.#manifest.catch((error) => {
      this.#manifest = undefined;
      throw error;
    });
    const response = await read(assetUrl(files, name));
    return context.decodeAudioData(await response.arrayBuffer());
  }
}

function start(output: Output, buffer: AudioBuffer, to: GainNode, loop = false) {
  const source = output.context.createBufferSource();
  source.buffer = buffer;
  source.loop = loop;
  source.connect(to);
  source.start();
  return source;
}

async function read(url: string): Promise<Response> {
  const response = await fetch(url);
  if (!response.ok) {
    throw new Error(`${url} answered ${response.status}`);
  }
  return response;
}

/** The game works without sound, so a missing one is not an error. */
function warn(error: unknown): void {
  console.warn("A sound could not be played.", error);
}

function readSettings(): SoundSettings {
  try {
    const saved = JSON.parse(window.localStorage.getItem(KEY) ?? "null");
    const volume = (value: unknown, otherwise: number) =>
      typeof value === "number" && value >= 0 && value <= 1 ? value : otherwise;
    return {
      muted: saved?.muted === true,
      music: volume(saved?.music, DEFAULTS.music),
      effects: volume(saved?.effects, DEFAULTS.effects),
    };
  } catch {
    // The browser refuses storage, or something else wrote there.
    return DEFAULTS;
  }
}

/** The one player of this page. */
export const sound = new SoundPlayer();
