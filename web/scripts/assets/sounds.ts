/** Sound as numbers from -1 to 1. */
type Wave = Float64Array;

// Effects need some brightness. The music is soft plucked strings, so a low rate is enough.
const EFFECT_RATE = 22_050;
const MUSIC_RATE = 12_000;

const NOTES = ["C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"];

/** The frequency of a note such as "A4", in hertz. */
export function pitch(note: string): number {
  const semitone = NOTES.indexOf(note.slice(0, -1)) + 12 * Number(note.slice(-1));
  return 440 * 2 ** ((semitone - 57) / 12);
}

function wave(seconds: number, at: (t: number, i: number) => number): Wave {
  return Float64Array.from({ length: Math.round(seconds * EFFECT_RATE) }, (_, i) =>
    at(i / EFFECT_RATE, i),
  );
}

/** Adds parts that start at different times, in seconds. */
function mix(...parts: readonly (readonly [start: number, part: Wave, gain?: number])[]): Wave {
  const offset = (start: number) => Math.round(start * EFFECT_RATE);
  const out = new Float64Array(Math.max(...parts.map(([start, p]) => offset(start) + p.length)));
  for (const [start, part, gain = 1] of parts) {
    for (const [i, value] of part.entries()) {
      out[offset(start) + i] = (out[offset(start) + i] as number) + value * gain;
    }
  }
  return out;
}

/** A tone whose overtones, given as [multiple, strength], fade faster the higher they are. */
function bell(hertz: number, seconds: number, decay: number, partials: [number, number][]): Wave {
  return wave(seconds, (t) =>
    partials.reduce(
      (sum, [multiple, strength]) =>
        sum +
        strength *
          Math.sin(2 * Math.PI * hertz * multiple * t) *
          Math.exp(-decay * Math.sqrt(multiple) * t),
      0,
    ),
  );
}

const STRING: [number, number][] = [1, 2, 3, 4, 5, 6].map((k) => [k, 1 / k]);
const METAL: [number, number][] = [
  [1, 1],
  [2.76, 0.6],
  [5.4, 0.35],
  [8.93, 0.2],
];

/** Fading noise. A low cutoff, from 0 to 1, makes it duller. */
function noise(seconds: number, decay: number, cutoff: number): Wave {
  let seed = 1;
  let smooth = 0;
  return wave(seconds, (t) => {
    seed = (Math.imul(seed, 1_664_525) + 1_013_904_223) >>> 0;
    smooth += cutoff * (seed / 2 ** 31 - 1 - smooth);
    return smooth * Math.exp(-decay * t);
  });
}

/** A tone that slides from one frequency to another and fades. */
function slide(from: number, to: number, seconds: number, decay: number): Wave {
  let phase = 0;
  return wave(seconds, (t) => {
    phase += (2 * Math.PI * (from + ((to - from) * t) / seconds)) / EFFECT_RATE;
    return Math.sin(phase) * Math.exp(-decay * t);
  });
}

/** A horn: strong overtones that swell and end softly. */
function horn(hertz: number, seconds: number): Wave {
  return wave(seconds, (t) => {
    const envelope = Math.min(1, t / 0.06, (seconds - t) / 0.12);
    let sum = 0;
    for (let k = 1; k <= 8; k++) {
      sum += (Math.sin(2 * Math.PI * hertz * k * t) * envelope ** (1 + k / 4)) / k;
    }
    return sum;
  });
}

const EFFECTS: Record<string, () => Wave> = {
  "ui-click": () => mix([0, noise(0.05, 90, 0.6)], [0, slide(1400, 900, 0.05, 70), 0.5]),
  "ui-confirm": () =>
    mix([0, bell(pitch("G5"), 0.3, 14, STRING)], [0.08, bell(pitch("C6"), 0.35, 12, STRING)]),
  "ui-error": () =>
    mix([0, bell(pitch("D3"), 0.2, 12, STRING)], [0.12, bell(pitch("C#3"), 0.3, 10, STRING)]),
  "unit-select": () => mix([0, noise(0.09, 45, 0.15), 2], [0, slide(320, 240, 0.12, 25)]),
  "unit-move": () =>
    mix(
      [0, noise(0.08, 50, 0.12), 2],
      [0.13, noise(0.08, 50, 0.1), 1.6],
      [0.26, noise(0.08, 50, 0.12), 2],
    ),
  "combat-melee": () =>
    mix(
      [0, bell(1150, 0.35, 11, METAL)],
      [0, noise(0.04, 80, 0.8)],
      [0.17, bell(1420, 0.4, 11, METAL), 0.8],
    ),
  "combat-shot": () => mix([0, noise(0.35, 16, 0.45)], [0, slide(180, 60, 0.2, 18), 0.8]),
  "combat-cannon": () => mix([0, noise(0.9, 6, 0.08), 3], [0, slide(110, 35, 0.8, 6), 1.2]),
  // A dull thud.
  "combat-hit": () => mix([0, noise(0.18, 28, 0.1), 3], [0, slide(150, 70, 0.18, 22)]),
  // A drum that falls behind.
  "combat-rout": () =>
    mix(
      [0, slide(200, 120, 0.25, 14)],
      [0, noise(0.1, 40, 0.15), 1.5],
      [0.2, slide(170, 95, 0.28, 12), 0.8],
      [0.46, slide(140, 70, 0.4, 9), 0.6],
    ),
  "build-complete": () =>
    mix(
      [0, noise(0.07, 60, 0.3), 1.5],
      [0.14, noise(0.07, 60, 0.3), 1.5],
      [0.3, bell(pitch("E5"), 0.4, 9, STRING), 0.7],
    ),
  "trade-coins": () =>
    mix(
      [0, bell(2300, 0.2, 22, METAL)],
      [0.06, bell(2750, 0.2, 22, METAL), 0.8],
      [0.13, bell(2050, 0.25, 18, METAL), 0.9],
    ),
  "diplomacy-bell": () => bell(pitch("A4"), 1.2, 3.5, METAL),
  "alert-horn": () => mix([0, horn(pitch("A3"), 0.35)], [0.38, horn(pitch("D4"), 0.6)]),
};

interface Tune {
  /** Seconds per beat. */
  beat: number;
  /** Notes as "<pitch>:<beats>", with "-" for a rest. */
  parts: readonly string[];
}

/** Written for this game, in modes that were common around 1500. */
const TUNES: Record<string, Tune> = {
  // A slow dance in Dorian mode.
  court: {
    beat: 0.5,
    parts: [
      `D4:2 A4:1 G4:1 F4:1 E4:1 F4:2 G4:1.5 A4:.5 A#4:1 A4:1 A4:3 -:1
       C5:2 B4:1 A4:1 G4:1 A4:1 F4:2 E4:1 F4:1 D4:1 C#4:1 D4:4`,
      `D3:1 A3:1 F3:1 A3:1 A#2:1 F3:1 D3:2 G2:1 D3:1 G3:1 E3:1 A2:1 E3:1 C#3:2
       F2:1 C3:1 F3:1 C3:1 E3:1 C3:1 D3:2 A2:2 A2:2 D3:1 A3:1 D3:2`,
    ],
  },
  // A lively dance in three, in Mixolydian mode.
  voyage: {
    beat: 0.375,
    parts: [
      `G4:1 B4:1 D5:1 E5:1.5 D5:.5 B4:1 C5:1 A4:1 C5:1 B4:2 G4:1
       A4:1 B4:1 C5:1 D5:1.5 C5:.5 B4:1 A4:1 F4:1 A4:1 G4:3
       D5:1 E5:1 F5:1 E5:1 D5:1 C5:1 B4:1 A4:1 F#4:1 G4:3`,
      `G2:1 D3:1 B3:1 E3:1 B3:2 A2:1 E3:1 C4:1 G2:1 D3:2
       F2:1 C3:1 A3:1 G2:1 D3:2 F2:1 C3:2 G2:1 D3:1 G3:1
       D3:1 A3:2 C3:1 G3:2 D3:1 A3:2 G2:1 D3:2`,
    ],
  },
};

/** Renders a tune. Notes that ring past the end continue at the start, so the loop has no gap. */
function play({ beat, parts }: Tune): Wave {
  const scores = parts.map((part) =>
    part.split(/\s+/).map((note) => {
      const [name = "", beats] = note.split(":");
      return { name, beats: Number(beats) };
    }),
  );
  const beats = Math.max(...scores.map((s) => s.reduce((sum, note) => sum + note.beats, 0)));
  const out = new Float64Array(Math.round(beats * beat * MUSIC_RATE));
  for (const [part, score] of scores.entries()) {
    let start = 0;
    for (const { name, beats } of score) {
      if (name !== "-") {
        pluck(out, Math.round(start * beat * MUSIC_RATE), pitch(name), part === 0 ? 1 : 0.7);
      }
      start += beats;
    }
  }
  return out;
}

function pluck(out: Wave, start: number, hertz: number, gain: number): void {
  for (let i = 0; i < 2 * MUSIC_RATE; i++) {
    const t = i / MUSIC_RATE;
    let sum = 0;
    // Overtones must stay under half the sample rate.
    for (let k = 1; k <= 7 && k * hertz < MUSIC_RATE / 2; k++) {
      sum += (Math.sin(2 * Math.PI * k * hertz * t) * Math.exp(-(1.6 + k) * t)) / k;
    }
    // A short attack and release, to avoid clicks.
    const envelope = Math.min(1, t / 0.004, (2 - t) / 0.1);
    const at = (start + i) % out.length;
    out[at] = (out[at] as number) + sum * envelope * gain;
  }
}

/** Encodes a wave as 16-bit mono PCM in a WAV file, the one format that every browser plays. */
export function wav(samples: Wave, rate: number): Uint8Array {
  const peak = samples.reduce((max, value) => Math.max(max, Math.abs(value)), 0);
  const bytes = new Uint8Array(44 + 2 * samples.length);
  const view = new DataView(bytes.buffer);
  const text = (at: number, value: string) => bytes.set(new TextEncoder().encode(value), at);
  text(0, "RIFF");
  view.setUint32(4, bytes.length - 8, true);
  text(8, "WAVEfmt ");
  view.setUint32(16, 16, true); // length of this section
  view.setUint16(20, 1, true); // PCM
  view.setUint16(22, 1, true); // channels
  view.setUint32(24, rate, true);
  view.setUint32(28, 2 * rate, true); // bytes per second
  view.setUint16(32, 2, true); // bytes per frame
  view.setUint16(34, 16, true); // bits per sample
  text(36, "data");
  view.setUint32(40, 2 * samples.length, true);
  for (const [i, value] of samples.entries()) {
    view.setInt16(44 + 2 * i, Math.round((value / peak) * 0.7 * 32_767), true);
  }
  return bytes;
}

export function sounds(): Map<string, Uint8Array> {
  const files = new Map<string, Uint8Array>();
  for (const [name, make] of Object.entries(EFFECTS)) {
    files.set(`audio/${name}.wav`, wav(make(), EFFECT_RATE));
  }
  for (const [name, tune] of Object.entries(TUNES)) {
    files.set(`audio/music-${name}.wav`, wav(play(tune), MUSIC_RATE));
  }
  return files;
}
