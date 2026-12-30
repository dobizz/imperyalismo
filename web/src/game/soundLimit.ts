/** Lets through only so many sounds that a crowd does not become noise. It knows no clock and plays nothing. */
export class SoundLimit<Name extends string> {
  readonly #gaps: Readonly<Record<Name, number>>;
  readonly #voices: number;
  readonly #last = new Map<Name, number>();
  #playing = 0;

  /** `gaps` are the least times between two sounds of a kind, and `voices` how many of all kinds may play at once. */
  constructor(gaps: Readonly<Record<Name, number>>, voices: number) {
    this.#gaps = gaps;
    this.#voices = voices;
  }

  /** Returns whether a sound may start now. If so, call `release` once when it has ended or could not start. */
  take(name: Name, now: number): boolean {
    const last = this.#last.get(name) ?? Number.NEGATIVE_INFINITY;
    if (this.#playing >= this.#voices || now - last < this.#gaps[name]) {
      return false;
    }
    this.#last.set(name, now);
    this.#playing++;
    return true;
  }

  release(): void {
    this.#playing--;
  }
}
