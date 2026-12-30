/** The historical events of `GET /api/catalogue`, for display. Which of them have happened is in the view. */

interface Named {
  readonly key: string;
  readonly name: string;
}

/** The kind decides which of the other fields there are. */
export interface EventEffect {
  readonly kind: string;
  readonly nation: string;
  readonly other?: string;
  /** What the relation of the two nations changes by. */
  readonly points?: number;
  /** Missing for money. */
  readonly good?: string;
  readonly percent?: number;
  /** In thousandths. */
  readonly amount?: number;
  readonly unit?: string;
  readonly province?: string;
  readonly count?: number;
}

export interface EventChoice extends Named {
  readonly effects: readonly EventEffect[];
}

export interface EventInfo extends Named {
  readonly text: string;
  readonly sources: readonly string[];
  /** Where the game differs from history, or empty. */
  readonly explanation: string;
  /** What happens at once, whatever the nation chooses. */
  readonly effects: readonly EventEffect[];
  readonly choices: readonly EventChoice[];
}

export interface History {
  /** Undefined until the data has loaded. */
  readonly info: (event: string) => EventInfo | undefined;
  readonly event: (key: string) => string;
}

export function newHistory(events: readonly EventInfo[] = []): History {
  const byKey = new Map(events.map((event) => [event.key, event]));
  return {
    info: (key) => byKey.get(key),
    event: (key) => byKey.get(key)?.name ?? key.replaceAll("_", " "),
  };
}

/** The name of a choice of an event. */
export const choiceName = (info: EventInfo | undefined, key: string): string =>
  info?.choices.find((choice) => choice.key === key)?.name ?? key.replaceAll("_", " ");
