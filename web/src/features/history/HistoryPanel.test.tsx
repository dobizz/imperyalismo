import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "../../game/bridge";
import { request } from "../../net/api";
import { CommandResultCode } from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome } from "../../net/matchStore";
import { newCatalogue } from "../economy/catalogue";
import { FakeStore } from "../economy/testEconomy";
import { said } from "../encyclopedia/testSaid";
import { usePanels } from "../panel/usePanels";
import { HistoryPanel } from "./HistoryPanel";
import { asked, historyCatalogue, historyView } from "./testHistory";
import { describeEffect } from "./words";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

const nations = ["Japan", "Mali"].map((name) => ({ key: name.toLowerCase(), name }));
let fake: FakeStore;

beforeEach(() => {
  vi.mocked(request).mockImplementation(async (_, path) => {
    if (path === "/api/nations") {
      return { nations };
    }
    return path === "/api/catalogue" ? historyCatalogue : { duration_days: 7, seats: [] };
  });
  fake = new FakeStore();
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

function Screen() {
  return (
    <HistoryPanel match="m" store={fake.store} bridge={new EventBridge()} panels={usePanels()} />
  );
}

const button = (name: string | RegExp) => screen.getByRole("button", { name });
const click = async (name: string | RegExp) =>
  act(async () => {
    button(name).focus();
    fireEvent.click(button(name));
  });
const answer = (outcome?: CommandOutcome) => act(async () => fake.answer(outcome));
const region = (name: string) => screen.getByRole("region", { name });

async function open(view = historyView(asked)) {
  fake.set({ view });
  render(<Screen />, { wrapper: StrictMode });
  await click(/^History/);
  await act(async () => {});
}

test("the button says how many events wait", async () => {
  render(<Screen />);
  expect(screen.queryByRole("button")).toBeNull();
  act(() => fake.set({ view: historyView() }));
  button("History");
  act(() => fake.set({ view: historyView(asked) }));
  button("History (1), waiting for you");
});

test("shows the text, the sources, the choices and what happens without an answer", async () => {
  await open();
  const plague = region("The plague");
  within(plague).getByText("Many died of the plague.");
  within(plague).getByText("In the game nobody dies.");
  within(plague).getByText(said("Mali loses 10% of its grain."));
  within(plague).getByText("A chronicle, p. 5");
  within(plague).getByText("A parish register");
  within(plague).getByText("Time left: 10 min. After that, “Stay” applies by itself.");
  const choices = within(plague).getByRole("group", { name: "What does your nation do?" });
  const [flee, stay] = within(choices).getAllByRole("radio");
  expect(within(choices).getByLabelText("Flee")).toBe(flee);
  const described = (radio?: HTMLElement) =>
    document.getElementById(radio?.getAttribute("aria-describedby") ?? "")?.textContent;
  expect(described(flee)).toBe(
    "The relation between Mali and Japan changes by −15.Mali pays Japan 50 ducats, or what it has left.2 pikemen join Mali in Graz, if it holds the town.",
  );
  expect(described(stay)).toBe(
    "This applies if you do not decide in time.Nothing else changes in the match.",
  );
  // Nothing is chosen for the player.
  expect(within(choices).queryByRole("radio", { checked: true })).toBeNull();
  expect(button("Decide")).toHaveProperty("disabled", true);
});

test("sends the decision once, and says when it has been made", async () => {
  await open();
  fireEvent.click(screen.getByLabelText("Flee"));
  await click("Decide");
  await click("Decide");
  expect(fake.sent).toEqual([{ case: "chooseEvent", value: { event: "plague", choice: "flee" } }]);
  const happened = [{ event: "plague", tick: 300, choice: "flee" }];
  act(() => fake.set({ view: historyView({ happened }) }));
  await answer();
  const done = screen.getByText(said("You decided on “The plague”: Flee."));
  expect(document.activeElement).toBe(done);
  screen.getByText("No event waits for a decision of your nation.");
});

test("says so if the event does not wait any more", async () => {
  await open();
  fireEvent.click(screen.getByLabelText("Stay"));
  await click("Decide");
  await click("Close");
  expect(document.activeElement).toBe(button(/^History/));
  await answer({ status: "rejected", code: CommandResultCode.INVALID_TARGET, tick: 1 });
  expect(screen.getByRole("alert").textContent).toBe(
    "Nothing was decided. The event does not wait for your decision any more.",
  );
});

test("lists what has happened, the latest first, and not what still waits", async () => {
  await open(
    historyView({
      ...asked,
      happened: [
        { event: "plague", tick: 300 },
        { event: "embassy", tick: 10_080 },
        { event: "great_comet", tick: 20_160, choice: "wait_and_see", byDefault: true },
      ],
    }),
  );
  await click("Past events");
  const names = screen.getAllByRole("heading", { level: 3 }).map((h) => h.textContent);
  expect(names).toEqual(["great comet (1502)", "An embassy (1501)"]);
  expect(region("great comet (1502)").textContent).toContain(
    "You did not decide in time, so this applied: wait and see",
  );
  const embassy = region("An embassy (1501)");
  expect(embassy.textContent).toContain("Envoys came from afar.");
  expect(embassy.textContent).toContain("Japan gives Mali 5 tea, or what it has left.");
  expect(embassy.textContent).not.toContain("decision");
});

test("a past decision is shown with what it did", async () => {
  await open(historyView({ happened: [{ event: "plague", tick: 300, choice: "flee" }] }));
  await click("Past events");
  const plague = region("The plague (1500)");
  expect(plague.textContent).toContain("Your decision: Flee");
  expect(plague.textContent).toContain("Mali pays Japan 50 ducats");
});

test("works without the names and texts", async () => {
  vi.mocked(request).mockReturnValue(new Promise(() => {}));
  await open();
  region("plague");
  screen.getByText("The text is loading.");
  screen.getByLabelText("flee");
  cleanup();
  await open(historyView());
  await click("Past events");
  screen.getByText("Your nation knows of no event that has happened in this match.");
});

test("says when it does not know what an event does", () => {
  const names = { catalogue: newCatalogue(historyCatalogue), nationName: (key: string) => key };
  expect(describeEffect({ kind: "earthquake", nation: "mali" }, names)).toContain(
    "Reload the page",
  );
  expect(
    describeEffect({ kind: "relation", nation: "mali", other: "japan", points: 10 }, names),
  ).toBe("The relation between mali and japan changes by +10.");
});

test("a decision cannot be sent again before the view has it", async () => {
  await open();
  fireEvent.click(screen.getByLabelText("Flee"));
  await click("Decide");
  await answer({ status: "accepted", tick: 601 });
  expect(button("Decide").getAttribute("aria-disabled")).toBe("true");
  await click("Decide");
  expect(fake.sent).toHaveLength(1);
});
