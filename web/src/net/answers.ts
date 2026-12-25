/** Matches the answers of the server to requests that are no commands, by a number of this client. */
export class Answers<T> {
  #nonce = 0;
  readonly #waiting = new Map<number, (answer: T | "unanswered") => void>();

  /** Sends something with a number of its own, and returns the answer, or that there was none. */
  ask(send: (nonce: number) => boolean): Promise<T | "unanswered" | "not-sent"> {
    const nonce = ++this.#nonce;
    if (!send(nonce)) {
      return Promise.resolve("not-sent");
    }
    return new Promise((resolve) => this.#waiting.set(nonce, resolve));
  }

  answer(nonce: number, answer: T) {
    this.#waiting.get(nonce)?.(answer);
    this.#waiting.delete(nonce);
  }

  /** The connection is gone, and with it the answers. */
  drop() {
    for (const resolve of this.#waiting.values()) {
      resolve("unanswered");
    }
    this.#waiting.clear();
  }
}
