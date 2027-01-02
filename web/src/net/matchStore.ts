/**
 * The client's side of the game socket, see "Game socket" and "Client store" in
 * docs/design/architecture.md. It knows nothing of React or Phaser: both subscribe to it.
 */
import { create, fromBinary, type MessageInitShape, toBinary } from "@bufbuild/protobuf";
import { Answers } from "./answers";
import { ApiError, request } from "./api";
import { ChatLine, type ChatLog, type ChatOutcome } from "./chat";
import {
  ClientMessageSchema,
  type CommandSchema,
  type PreviewOrdersSchema,
} from "./gen/imperyalismo/v1/client_pb";
import {
  type AwayReport,
  ChatResultCode,
  type CommandResult,
  CommandResultCode,
  type GameOver,
  type OrdersPreview,
  type ServerMessage,
  ServerMessageSchema,
} from "./gen/imperyalismo/v1/server_pb";
import { applyDelta, fromSnapshot, type View, ViewError } from "./view";

const PROTOCOL = 1;

// Waits between two connections. Each doubles the one before, up to the cap, and then a random part
// of up to half is taken off, so that clients of a server that restarts do not all come at once.
const FIRST_WAIT = 500;
const LONGEST_WAIT = 30_000;
/** After "too many messages" the wait is at least half of this. */
const FLOOD_WAIT = 60_000;
/** A connection that was live this long has shown that it works, so earlier trouble is forgotten. */
const STABLE = 30_000;

/** The server sends a view five times a second. After this much silence the client asks for a sign. */
const QUIET = 5_000;
/** And after this much it gives the connection up. It is also how long connecting may take. */
const DEAD = 15_000;

/** The server takes this many commands of a socket without a result. */
const MOST_UNANSWERED = 32;
/** The most commands that are unanswered or wait to be sent. */
const MOST_PENDING = 128;
/** The largest message that the server reads, in bytes. */
const LARGEST_MESSAGE = 4096;
/** The number that takes the most bytes. */
const LARGEST_NONCE = 2 ** 32 - 1;
/** How often a command that is rate limited is sent again, after 1, 2, 4, 8 and 16 seconds. */
const MOST_RETRIES = 5;

/** Why the client has stopped connecting. */
export type EndReason =
  | "signed-out"
  | "no-seat"
  /** The player has lost, or the match is over. There is nothing left to see. */
  | "over"
  | "not-running"
  | "paused"
  /** The game was updated since the match began, and no server can run it now. */
  | "suspended"
  | "refused"
  | "seat-taken"
  | "replaced"
  | "outdated"
  | "fault";

export type Connection =
  | { readonly phase: "idle" | "connecting" | "live" | "reconnecting" }
  | { readonly phase: "ended"; readonly reason: EndReason };

/** What a command asks for. */
export type Intention = NonNullable<MessageInitShape<typeof CommandSchema>["intention"]>;

export type CommandOutcome =
  | { readonly status: "accepted"; readonly tick: number }
  | { readonly status: "rejected"; readonly code: CommandResultCode; readonly tick: number }
  /** The connection ended or the store closed first. The command may or may not have run. */
  | { readonly status: "unanswered" }
  /** It never left: the store is not open, too many commands wait, or it is too large to read. */
  | { readonly status: "not-sent"; readonly reason: "closed" | "queue-full" | "too-large" };

/** What to look at besides the standing orders as they are: a rule, its place, and reserves. */
export type PreviewRequest = Omit<
  Exclude<MessageInitShape<typeof PreviewOrdersSchema>, { $typeName: string }>,
  "nonce"
>;

/** The answer of the server, or that there was none. It is only a look, so it can be asked for again. */
export type PreviewOutcome = Readonly<OrdersPreview> | "unanswered" | "not-sent";

export interface PendingCommand {
  readonly id: string;
  readonly intention: Intention;
  /** The server has accepted it, and a view of this tick or a later one has what it did. */
  readonly shownAt?: number;
}

/**
 * The commands that are still pending once the server has accepted one that ran at a tick. Its answer comes before the view
 * with its effect, and may overtake others that are on their way. It is 0 for a command that had run before it was sent again:
 * the next view has what that did.
 */
export function afterAccepted(
  pending: readonly PendingCommand[],
  id: string,
  ran: number,
  now: number,
): readonly PendingCommand[] {
  const shownAt = ran || now + 1;
  return pending.flatMap((one) =>
    one.id !== id ? [one] : shownAt > now ? [{ ...one, shownAt }] : [],
  );
}

/** The commands that are still pending with the view of a tick. It is the same list if they all are. */
export function afterView(
  pending: readonly PendingCommand[],
  tick: number,
): readonly PendingCommand[] {
  const left = pending.filter(({ shownAt }) => shownAt === undefined || shownAt > tick);
  return left.length === pending.length ? pending : left;
}

export interface MatchState {
  readonly connection: Connection;
  /** What the player knows, or null before the first view. */
  readonly view: View | null;
  /** The view is from a connection that is gone, so it is out of date. */
  readonly stale: boolean;
  /** The commands without a result, and those that the server accepted and the view does not show yet, oldest first. */
  readonly pending: readonly PendingCommand[];
  /** What the players say, or null before the server has told it. */
  readonly chat: ChatLog | null;
  /** What happened before this visit, or null if the server has told nothing. It stays until the store closes. */
  readonly report: AwayReport | null;
  /** How the match ended for the player, or null if it did not, or if the server could not say it here. */
  readonly over: GameOver | null;
}

interface Command {
  readonly id: string;
  readonly bytes: Uint8Array<ArrayBuffer>;
  readonly settle: (outcome: CommandOutcome) => void;
  /** Sent on this connection and not answered. */
  sent: boolean;
  retries: number;
}

// Lasting answers to a request for a ticket. All others may pass.
const REFUSALS = new Map<string, EndReason>([
  ["not_signed_in", "signed-out"],
  ["not_found", "no-seat"],
  ["match_not_running", "not-running"],
  ["match_paused", "paused"],
  ["match_suspended", "suspended"],
  ["eliminated", "over"],
  ["match_over", "over"],
  ["foreign_origin", "refused"],
]);

// Close codes after which the client does not connect again by itself.
const FINAL_CODES = new Map<number, EndReason>([
  [1009, "fault"],
  [4000, "fault"],
  [4001, "outdated"],
  [4003, "signed-out"],
  [4004, "seat-taken"],
  [4005, "replaced"],
  [4010, "over"],
]);

/** Codes after which each wait is longer than the last, even if a view arrived in between. */
const TROUBLE = new Set([1011, 4006, 4009]);
const TOO_MANY_MESSAGES = 4009;

const IDLE: MatchState = {
  connection: { phase: "idle" },
  view: null,
  stale: false,
  pending: [],
  chat: null,
  report: null,
  over: null,
};

export class MatchStore {
  #state = IDLE;
  readonly #listeners = new Set<() => void>();
  readonly #match: string;

  /** Aborts the current attempt to connect, and tells its late answers to do nothing. */
  #attempt?: AbortController;
  #socket?: WebSocket;
  /** The number of the last view on this connection, once it has one. */
  #sequence?: number;
  #heard = 0;
  #watch?: ReturnType<typeof setInterval>;

  #retry?: ReturnType<typeof setTimeout>;
  /** The earliest time at which the client may connect again, if the server named one. */
  #notBefore = 0;
  #failures = 0;
  #troubles = 0;
  #liveSince?: number;

  #commands: Command[] = [];
  readonly #chat = new ChatLine();
  readonly #previews = new Answers<OrdersPreview>();
  /** No command is sent before this time. */
  #holdUntil = 0;
  #hold?: ReturnType<typeof setTimeout>;

  constructor(match: string) {
    this.#match = match;
  }

  // These two are fields, so that useSyncExternalStore can take them as they are.
  readonly subscribe = (listener: () => void): (() => void) => {
    this.#listeners.add(listener);
    return () => this.#listeners.delete(listener);
  };

  readonly getState = (): MatchState => this.#state;

  /** Connects, and stays connected until {@link close}. Does nothing if it is open already. */
  open() {
    if (this.#state.connection.phase !== "idle") {
      return;
    }
    window.addEventListener("online", this.#online);
    this.#connect("connecting");
  }

  /** Stops, leaving no timer, listener or socket behind, and forgets the view. */
  close() {
    this.#stop();
    this.#failures = this.#troubles = this.#notBefore = this.#holdUntil = 0;
    const settled = this.#takeCommands();
    this.#set(IDLE);
    settle(settled, { status: "unanswered" });
  }

  /** Connects again after the end, when the player asks for it. */
  reconnect() {
    if (this.#state.connection.phase !== "ended") {
      return;
    }
    this.#failures = this.#troubles = this.#notBefore = 0;
    window.addEventListener("online", this.#online);
    this.#connect(this.#state.view ? "reconnecting" : "connecting");
  }

  /**
   * Asks the server to do something, and says what became of it. It stays pending until the server
   * answers, over new connections if need be, and if it was accepted until the view shows what it did. The client never
   * guesses the result.
   */
  send(intention: Intention): Promise<CommandOutcome> {
    const { phase } = this.#state.connection;
    if (phase === "idle" || phase === "ended") {
      return Promise.resolve({ status: "not-sent", reason: "closed" });
    }
    if (this.#commands.length >= MOST_PENDING) {
      return Promise.resolve({ status: "not-sent", reason: "queue-full" });
    }
    const id = crypto.randomUUID();
    const bytes = encode({ case: "command", value: { clientCommandId: id, intention } });
    if (bytes.length > LARGEST_MESSAGE) {
      return Promise.resolve({ status: "not-sent", reason: "too-large" });
    }
    return new Promise((resolve) => {
      this.#commands.push({ id, bytes, settle: resolve, sent: false, retries: 0 });
      this.#flush();
      this.#set({ pending: [...this.#state.pending, { id, intention }] });
    });
  }

  /** Sends a message to a nation, or to everyone if `recipient` is empty. It shows once the server has it. */
  say(recipient: string, body: string): Promise<ChatOutcome> {
    return this.#talk((nonce) => ({ case: "sendChat", value: { nonce, recipient, body } }));
  }

  /** Hides what a nation says from now on, and what it has said, or shows it again. */
  mute(nation: string, muted: boolean): Promise<ChatOutcome> {
    return this.#talk((nonce) => ({ case: "muteNation", value: { nonce, nation, muted } }));
  }

  /** Asks what the standing orders would do now. Nothing changes by it. */
  preview(request: PreviewRequest): Promise<PreviewOutcome> {
    return this.#previews.ask((nonce) => {
      const bytes = encode({ case: "previewOrders", value: { ...request, nonce } });
      return this.#sequence !== undefined && bytes.length <= LARGEST_MESSAGE && this.#write(bytes);
    });
  }

  #talk(message: (nonce: number) => FromClient): Promise<ChatOutcome> {
    if (encode(message(LARGEST_NONCE)).length > LARGEST_MESSAGE) {
      return Promise.resolve(ChatResultCode.INVALID_TEXT);
    }
    return this.#chat.ask(
      (nonce) => this.#sequence !== undefined && this.#write(encode(message(nonce))),
    );
  }

  #connect(phase: "connecting" | "reconnecting") {
    const attempt = new AbortController();
    this.#attempt = attempt;
    this.#heard = Date.now();
    this.#watch = setInterval(this.#check, QUIET);
    this.#set({ connection: { phase }, stale: this.#state.view !== null });
    this.#dial(attempt.signal);
  }

  async #dial(signal: AbortSignal) {
    let ticket: string;
    try {
      // A ticket works once, so every connection needs a new one. It goes nowhere but into the
      // handshake.
      const path = `/api/matches/${this.#match}/ticket`;
      ({ ticket } = await request<{ ticket: string }>("POST", path, undefined, signal));
    } catch (error) {
      if (!signal.aborted) {
        this.#refused(error);
      }
      return;
    }
    if (signal.aborted) {
      return;
    }
    const scheme = window.location.protocol === "https:" ? "wss" : "ws";
    const socket = new WebSocket(`${scheme}://${window.location.host}/ws/matches/${this.#match}`, [
      "imperyalismo.v1",
      `ticket.${ticket}`,
    ]);
    socket.binaryType = "arraybuffer";
    socket.onopen = () =>
      socket.send(encode({ case: "hello", value: { protocolVersion: PROTOCOL } }));
    socket.onmessage = (event: MessageEvent) => this.#receive(event.data);
    socket.onclose = (event) => this.#closed(event.code);
    this.#socket = socket;
  }

  #refused(error: unknown) {
    const code = error instanceof ApiError ? error.code : "";
    const reason = REFUSALS.get(code);
    if (reason) {
      this.#end(reason);
      return;
    }
    const retryAfter = error instanceof ApiError ? error.retryAfter : undefined;
    this.#again(retryAfter === undefined ? 0 : retryAfter * 1000);
  }

  #closed(code: number) {
    const reason = FINAL_CODES.get(code);
    if (reason) {
      this.#end(reason);
      return;
    }
    // A match that stopped (4007) is like a lost connection: the next ticket says whether it runs.
    this.#again(
      code === TOO_MANY_MESSAGES ? jittered(FLOOD_WAIT) : 0,
      TROUBLE.has(code) ? "trouble" : undefined,
    );
  }

  /** Drops the connection and makes another one later, no earlier than `atLeast` from now. */
  #again(atLeast: number, trouble?: "trouble") {
    if (trouble) {
      if (this.#liveSince !== undefined && Date.now() - this.#liveSince >= STABLE) {
        this.#troubles = 0;
      }
      this.#troubles++;
    }
    this.#drop();
    const doublings = Math.max(this.#failures, this.#troubles - 1);
    this.#failures++;
    const wait = Math.max(atLeast, jittered(Math.min(LONGEST_WAIT, FIRST_WAIT * 2 ** doublings)));
    this.#notBefore = Date.now() + atLeast;
    this.#wait(wait);
    const phase = this.#state.view ? "reconnecting" : "connecting";
    this.#set({ connection: { phase }, stale: this.#state.view !== null });
  }

  #wait(time: number) {
    clearTimeout(this.#retry);
    this.#retry = setTimeout(() => {
      this.#retry = undefined;
      this.#connect(this.#state.view ? "reconnecting" : "connecting");
    }, time);
  }

  /** The network is back, so there is no point in waiting longer than the server asked for. */
  readonly #online = () => {
    if (this.#retry !== undefined) {
      this.#wait(Math.max(this.#notBefore - Date.now(), Math.random() * FIRST_WAIT));
    }
  };

  /** Notices a connection that says nothing, which a browser may take minutes to see. */
  readonly #check = () => {
    const silence = Date.now() - this.#heard;
    if (silence >= DEAD) {
      this.#again(0);
    } else if (silence >= QUIET && this.#sequence !== undefined) {
      this.#write(encode({ case: "ping", value: { nonce: 0 } }));
    }
  };

  /** Ends everything that belongs to the current connection. */
  #drop() {
    this.#attempt?.abort();
    this.#attempt = undefined;
    clearInterval(this.#watch);
    clearTimeout(this.#hold);
    if (this.#socket) {
      const socket = this.#socket;
      this.#socket = undefined;
      socket.onopen = socket.onmessage = socket.onclose = null;
      socket.close();
    }
    this.#chat.drop();
    this.#previews.drop();
    this.#sequence = undefined;
    this.#liveSince = undefined;
    for (const command of this.#commands) {
      command.sent = false;
    }
  }

  #stop() {
    this.#drop();
    clearTimeout(this.#retry);
    this.#retry = undefined;
    window.removeEventListener("online", this.#online);
  }

  #end(reason: EndReason, over: GameOver | null = null) {
    this.#stop();
    const settled = this.#takeCommands();
    this.#set({
      // What the player knew of the match goes with the seat.
      ...(reason === "over" && { view: null, chat: null, report: null, over }),
      connection: { phase: "ended", reason },
      stale: reason !== "over" && this.#state.view !== null,
      pending: [],
    });
    settle(settled, { status: "unanswered" });
  }

  #receive(data: unknown) {
    let message: ServerMessage["message"];
    let view: View | undefined;
    try {
      message = fromBinary(ServerMessageSchema, new Uint8Array(data as ArrayBuffer)).message;
      view = this.#nextView(message);
    } catch {
      // Never guess. A new connection starts with a new snapshot.
      this.#again(0, "trouble");
      return;
    }
    if (message.case === "gameOver") {
      this.#end("over", message.value); // It may come instead of the first view.
      return;
    }
    const chat = this.#chat.next(this.#state.chat, message);
    if (chat !== this.#state.chat) {
      this.#set({ chat }); // It may come before the first view.
    }
    if (this.#sequence === undefined && !view) {
      return; // Connecting is not done before the first view, however much else arrives.
    }
    this.#heard = Date.now();
    if (message.case === "commandResult") {
      this.#answer(message.value);
    } else if (message.case === "ordersPreview") {
      this.#previews.answer(message.value.nonce, message.value);
    } else if (message.case === "awayReport") {
      this.#report(message.value);
    } else if (view) {
      this.#show(view);
    }
  }

  /** A new connection of the same visit brings the report again, which is no news. */
  #report(report: AwayReport) {
    if (!report.again || this.#state.report === null) {
      this.#set({ report });
    }
  }

  /** Returns the view after a message, if it is one that changes it. */
  #nextView(message: ServerMessage["message"]): View | undefined {
    if (message.case === "viewSnapshot") {
      const view = fromSnapshot(message.value);
      this.#sequence = message.value.sequence;
      return view;
    }
    if (message.case !== "viewDelta") {
      return undefined;
    }
    const delta = message.value;
    const view = this.#state.view;
    if (this.#sequence === undefined || !view || delta.sequence !== this.#sequence + 1) {
      throw new ViewError(`delta ${delta.sequence} after view ${this.#sequence}`);
    }
    const next = applyDelta(view, delta);
    this.#sequence = delta.sequence;
    // A delta that says nothing leaves the view as it is, so that nothing is drawn again.
    const same =
      next.tick === view.tick &&
      next.hexes === view.hexes &&
      next.towns === view.towns &&
      next.units === view.units &&
      next.lastSeen === view.lastSeen &&
      next.economy === view.economy;
    return same ? undefined : next;
  }

  #show(view: View) {
    const first = this.#state.connection.phase !== "live";
    if (first) {
      this.#failures = 0;
      this.#liveSince = Date.now();
      this.#flush();
    }
    const { connection, pending } = this.#state;
    this.#set({
      connection: first ? { phase: "live" } : connection,
      view,
      stale: false,
      // The first view of a connection is newer than every answer on the ones before it, whatever its tick is.
      pending: afterView(pending, first ? Number.POSITIVE_INFINITY : view.tick),
    });
  }

  /** Sends the commands that wait, in their order, as far as the server takes them. */
  #flush() {
    clearTimeout(this.#hold);
    if (this.#sequence === undefined) {
      return; // The first view flushes.
    }
    const held = this.#holdUntil - Date.now();
    if (held > 0) {
      this.#hold = setTimeout(() => this.#flush(), held);
      return;
    }
    let unanswered = this.#commands.filter((command) => command.sent).length;
    for (const command of this.#commands) {
      if (unanswered >= MOST_UNANSWERED) {
        break;
      }
      if (!command.sent && this.#write(command.bytes)) {
        command.sent = true;
        unanswered++;
      }
    }
  }

  #write(bytes: Uint8Array<ArrayBuffer>): boolean {
    if (this.#socket?.readyState !== WebSocket.OPEN) {
      return false;
    }
    this.#socket.send(bytes);
    return true;
  }

  #answer({ clientCommandId, code, tick }: CommandResult) {
    const command = this.#commands.find((waiting) => waiting.id === clientCommandId);
    if (!command) {
      return;
    }
    // "Rate limited" means that the server did not take it, so it goes again with the same ID. The
    // ones after it wait, to keep their order.
    if (code === CommandResultCode.RATE_LIMITED && command.retries < MOST_RETRIES) {
      command.sent = false;
      this.#holdUntil = Math.max(this.#holdUntil, Date.now() + 1000 * 2 ** command.retries);
      command.retries++;
      this.#flush();
      return;
    }
    this.#commands.splice(this.#commands.indexOf(command), 1);
    this.#flush();
    const accepted = code === CommandResultCode.ACCEPTED;
    const { pending, view } = this.#state;
    this.#set({
      pending: accepted
        ? afterAccepted(pending, command.id, tick, view?.tick ?? 0)
        : pending.filter(({ id }) => id !== command.id),
    });
    command.settle(accepted ? { status: "accepted", tick } : { status: "rejected", code, tick });
  }

  #takeCommands(): Command[] {
    const commands = this.#commands;
    this.#commands = [];
    return commands;
  }

  /** Changes the state and tells the listeners, who may call the store again. So call it last. */
  #set(changes: Partial<MatchState>) {
    this.#state = { ...this.#state, ...changes };
    for (const listener of this.#listeners) {
      listener();
    }
  }
}

function settle(commands: readonly Command[], outcome: CommandOutcome) {
  for (const command of commands) {
    command.settle(outcome);
  }
}

function jittered(wait: number): number {
  return wait - Math.random() * (wait / 2);
}

type FromClient = MessageInitShape<typeof ClientMessageSchema>["message"];

function encode(message: FromClient) {
  return toBinary(ClientMessageSchema, create(ClientMessageSchema, { message }));
}
