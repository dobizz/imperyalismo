import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "../../game/bridge";
import { request } from "../../net/api";
import { ScoreBand } from "../../net/gen/imperyalismo/v1/score_pb";
import { FakeStore } from "../economy/testEconomy";
import { usePanels } from "../panel/usePanels";
import { DiplomacyPanel } from "./DiplomacyPanel";
import { diplomaticView, type Sent, sentDiplomacy } from "./testDiplomacy";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

const { TRAILING, WEAK, AVERAGE, STRONG, LEADING } = ScoreBand;
const nations = ["Japan", "Mali", "Ming"].map((name) => ({ key: name.toLowerCase(), name }));
let fake: FakeStore;

beforeEach(() => {
  vi.mocked(request).mockImplementation(async (_, path) =>
    path === "/api/nations" ? { nations } : sentDiplomacy,
  );
  fake = new FakeStore();
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const Screen = () => (
  <DiplomacyPanel store={fake.store} bridge={new EventBridge()} panels={usePanels()} />
);
const click = async (name: string) =>
  act(async () => fireEvent.click(screen.getByRole("button", { name })));
const see = (scoreboard: Sent["scoreboard"], tick: number) => ({
  view: { ...diplomaticView(scoreboard ? { scoreboard } : {}), tick },
});

async function open(scoreboard: Sent["scoreboard"], tick: number) {
  fake.set(see(scoreboard, tick));
  render(<Screen />, { wrapper: StrictMode });
  await click("Diplomacy");
  await click("Standings");
}

const page = () => screen.getByRole("region", { name: "Standings" });
const entries = () =>
  within(screen.getByRole("list", { name: "Nations by name" }))
    .getAllByRole("listitem")
    .map(({ textContent }) => textContent);

test("shows the bands of every nation in words, by name, and how old they are", async () => {
  await open(
    {
      tick: 18_000,
      nations: [
        { nation: "ming", economy: WEAK, diplomacy: AVERAGE, military: TRAILING },
        { nation: "japan", economy: STRONG, diplomacy: LEADING, military: WEAK },
      ],
    },
    7 * 18_000 + 12 * 300,
  );
  expect(page().textContent).toMatch("how the nations stood 6 h 12 min ago");
  expect(entries()).toEqual([
    "JapanEconomystrongDiplomacyleadingMilitaryweak",
    "Ming (you)EconomyweakDiplomacyaverageMilitarytrailing",
  ]);
  expect(page().textContent).toMatch("trailing, weak, average, strong, leading");
  expect(page().textContent).toMatch("not even about their own nation");

  await act(async () => fake.set(see({ tick: 36_000, nations: [{ nation: "mali" }] }, 8 * 18_000)));
  expect(page().textContent).toMatch("how the nations stood 6 h ago");
  expect(entries()).toEqual(["MaliEconomyunknownDiplomacyunknownMilitaryunknown"]);
});

test("says that there are none in the first hours", async () => {
  await open(undefined, 300);
  expect(page().textContent).toMatch("There are no standings yet.");
  expect(screen.queryByRole("list", { name: "Nations by name" })).toBeNull();
  expect(page().textContent).toMatch("Military: army and navy, points in wars");
});
