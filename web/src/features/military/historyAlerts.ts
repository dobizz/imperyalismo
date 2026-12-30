/** What the player should hear of historical events, found by comparing two views. See alerts.ts. */
import type { View } from "../../net/view";

/** An event asks the player to choose. */
export type HistoryAlertKind = "question";

export function historyEvents(before: View, now: View): { readonly kind: HistoryAlertKind }[] {
  const [old, events] = [before.historicalEvents, now.historicalEvents];
  const isNew = events?.questions.some(
    ({ event, askedTick }) =>
      !old?.questions.some((q) => q.event === event && q.askedTick === askedTick),
  );
  return old !== events && isNew ? [{ kind: "question" }] : [];
}
