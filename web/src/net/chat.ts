/** What the client knows of the chat of a match, see "Chat" in docs/design/architecture.md. */
import type {
  ChatHistory,
  ChatMessage,
  ChatResult,
  ChatResultCode,
  ServerMessage,
} from "./gen/imperyalismo/v1/server_pb";

/** Something that a player wrote. The text comes from a stranger: show it as text and nothing else. */
export interface ChatEntry {
  /** Counts up on this client, and says nothing about the match. */
  readonly id: number;
  /** The key of a nation. */
  readonly sender: string;
  /** The key of a nation, or empty for everyone. */
  readonly recipient: string;
  readonly body: string;
  readonly sentAt: Date;
  /** It came while the client was connected, and not with what was said before. */
  readonly live: boolean;
}

export interface ChatLog {
  /** What the player may read, oldest first. */
  readonly messages: readonly ChatEntry[];
  /** The nations whose messages the player does not get. */
  readonly muted: ReadonlySet<string>;
}

/**
 * What became of a message or a mute: the answer of the server, that the connection ended before it, or that it
 * never left. It is never sent again by itself, because the server could have it already.
 */
export type ChatOutcome = ChatResultCode | "unanswered" | "not-sent";

/** The most messages that a client keeps. */
const MOST_KEPT = 500;

/** Follows the chat, and matches the answers of the server to what the player asked. */
export class ChatLine {
  #entries = 0;
  #nonce = 0;
  readonly #waiting = new Map<number, (outcome: ChatOutcome) => void>();

  /** Sends something with a number of its own, and returns what became of it. */
  ask(send: (nonce: number) => boolean): Promise<ChatOutcome> {
    const nonce = ++this.#nonce;
    if (!send(nonce)) {
      return Promise.resolve("not-sent");
    }
    return new Promise((resolve) => this.#waiting.set(nonce, resolve));
  }

  /** The connection is gone, and with it the answers. */
  drop() {
    for (const resolve of this.#waiting.values()) {
      resolve("unanswered");
    }
    this.#waiting.clear();
  }

  /** Returns the log after a message of the server. It is the same one if nothing changed. */
  next(log: ChatLog | null, message: ServerMessage["message"]): ChatLog | null {
    switch (message.case) {
      case "chatHistory":
        return this.#history(message.value);
      case "chatMessage":
        return (
          log && {
            ...log,
            messages: [...log.messages, this.#entry(message.value, true)].slice(-MOST_KEPT),
          }
        );
      case "chatResult":
        this.#answer(message.value);
    }
    return log;
  }

  #history({ messages, muted }: ChatHistory): ChatLog {
    return { messages: messages.map((one) => this.#entry(one, false)), muted: new Set(muted) };
  }

  #entry({ sender, recipient, body, sentAt }: ChatMessage, live: boolean): ChatEntry {
    const at = new Date(Number(sentAt) * 1000);
    return { id: ++this.#entries, sender, recipient, body, sentAt: at, live };
  }

  #answer({ nonce, code }: ChatResult) {
    this.#waiting.get(nonce)?.(code);
    this.#waiting.delete(nonce);
  }
}
