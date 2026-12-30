import { expect, test } from "vitest";
import type { View } from "../../net/view";
import { choicesOf } from "../account/browserAlerts";
import { asked, historyView } from "../history/testHistory";
import { describeAlert, NO_ALERTS, nextAlerts } from "./alerts";

const news = (before: View, now: View) =>
  nextAlerts(NO_ALERTS, before, now, new Set()).list.map((alert) =>
    describeAlert(alert, "", (key) => key),
  );

test("tells once that an event asks the player", () => {
  const words = "An event of history waits for your decision. It is under History.";
  const waits = historyView(asked);
  expect(news(historyView(), waits)).toEqual([words]);
  expect(choicesOf(historyView(), waits)).toEqual(["proposal"]);
  expect(news(waits, waits)).toEqual([]);
  // Another event changes the list, but asks nothing.
  const more = { ...asked, happened: [{ event: "embassy", tick: 400 }] };
  expect(news(waits, historyView(more))).toEqual([]);
  // The same event can come again.
  const again = asked.questions.map((q) => ({ ...q, askedTick: 900 }));
  expect(news(waits, historyView({ questions: again }))).toEqual([words]);
  expect(news(waits, historyView({ happened: asked.happened }))).toEqual([]);
});
