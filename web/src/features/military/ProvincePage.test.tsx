import type { MessageInitShape } from "@bufbuild/protobuf";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "../../game/bridge";
import { request } from "../../net/api";
import {
  CommandResultCode,
  type EconomySchema,
  WaitReason,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { View } from "../../net/view";
import { EconomyPanel } from "../economy/EconomyPanel";
import { economy, FakeStore, province } from "../economy/testEconomy";
import { usePanels } from "../panel/usePanels";
import { blockade, occupation, sentMilitary, siege } from "./testMilitary";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

let fake: FakeStore;
beforeEach(() => {
  fake = new FakeStore();
  vi.mocked(request).mockImplementation(async (_, path) =>
    path === "/api/nations"
      ? { nations: [{ key: "bavaria", name: "Bavaria" }] }
      : {
          ...sentMilitary,
          techs: [{ key: "matchlock", name: "Matchlock", requires: [], effects: [] }],
        },
  );
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

type SentEconomy = MessageInitShape<typeof EconomySchema>;
const TERMS: SentEconomy["unitTerms"] = [
  {
    unit: "junks",
    people: 1_000n,
    minutes: 6,
    strength: 1_000,
    cost: [{ good: "", amount: 90_000n }],
  },
  {
    ...{ unit: "arquebusiers", people: 1_000n, minutes: 3, strength: 1_100, locked: true },
    cost: [{ good: "", amount: 60_000n }],
  },
  {
    ...{ unit: "archers", people: 1_000n, minutes: 2, strength: 1_000 },
    cost: [
      { good: "", amount: 50_000n },
      { good: "timber", amount: 2_000n },
    ],
  },
  { unit: "mystery", minutes: 1, locked: true },
];
const recruits = (
  recruitment: NonNullable<Parameters<typeof province>[0]>["recruitment"] = [],
  more: Parameters<typeof province>[0] = {},
) => economy({ unitTerms: TERMS, provinces: [province({ recruitment, ...more })] });

const Screen = () => (
  <EconomyPanel store={fake.store} bridge={new EventBridge()} panels={usePanels()} />
);
async function open(first = recruits()) {
  fake.show(first);
  render(<Screen />);
  await click("Economy");
  await click("Provinces");
}
const click = async (name: string) =>
  act(async () => fireEvent.click(screen.getByRole("button", { name })));
const training = () => screen.getByRole("region", { name: "Units in training" });
const select = () => within(training()).getByLabelText("New unit") as HTMLSelectElement;
const choose = (unit: string) => fireEvent.change(select(), { target: { value: unit } });

test("trains a unit, and says what it takes", async () => {
  await open();
  expect(training().textContent).toContain("No unit is being trained.");
  expect(training().textContent).toContain("This one has none.");
  // Ships need a coast, and what is locked comes last.
  expect([...select().options].map(({ text }) => text)).toEqual([
    ...["Choose a unit", "Archers", "Arquebusiers (locked)", "mystery (locked)"],
  ]);
  await act(async () => fireEvent.submit(select().form as HTMLFormElement));
  expect(fake.sent).toEqual([]);
  choose("archers");
  expect(training().textContent).toContain(
    "Costs 50 ducats and 2 timber, takes 1 of the laborers and 2 min. Its strength is 1.",
  );
  expect(training().textContent).toContain("Upkeep: 0.5 ducats and 1 food a minute.");
  await click("Train");
  expect(fake.sent).toEqual([
    { case: "recruitUnit", value: { province: "vienna", unit: "archers" } },
  ]);
  expect(training().textContent).toContain("Archers: sent, not yet in the queue.");
  await act(async () =>
    fake.answer({ status: "rejected", code: CommandResultCode.NOT_ABLE, tick: 1 }),
  );
  expect(screen.getByRole("alert").textContent).toContain("The queue of the province is full");
});

test("says which technology a unit needs, and does not order it", async () => {
  await open();
  choose("arquebusiers");
  expect(training().textContent).toContain("Locked: your nation needs Matchlock for it.");
  expect(training().textContent).toContain("1 food, and 0.05 gunpowder a minute.");
  await click("Train");
  expect(fake.sent).toEqual([]);
  choose("mystery");
  expect(training().textContent).toContain("Locked: your nation needs a technology for it.");
});

test("offers ships on a coast, and nothing if the server says nothing about units", async () => {
  await open(recruits([], { harbour: true }));
  expect([...select().options].map(({ text }) => text)).toContain("Junks");
  expect(training().textContent).not.toContain("This one has none.");
  act(() => fake.show(economy()));
  expect(screen.queryByRole("region", { name: "Units in training" })).toBeNull();
});

test("shows the queue, moves and cancels its orders, and says why they wait", async () => {
  await open(
    recruits([
      { id: 1, unit: "archers", done: 1, needed: 2, wait: WaitReason.OCCUPIED },
      { id: 2, unit: "junks", needed: 6, wait: WaitReason.WORKERS },
    ]),
  );
  expect(training().textContent).toContain(
    "Archers1 of 2 min done. Waits: another nation occupies the province.",
  );
  expect(training().textContent).toContain("Waits: the province has too few laborers to spare.");
  await click("Train Junks earlier");
  await click("Cancel Archers");
  expect(fake.sent).toEqual([
    { case: "moveRecruitment", value: { province: "vienna", recruitment: 2, position: 0 } },
    { case: "cancelRecruitment", value: { province: "vienna", recruitment: 1 } },
  ]);
  expect(training().textContent).toContain("Moving…");
  expect(training().textContent).toContain("Cancelling…");
});

test("what waits in training is among the shortages of a good", async () => {
  await open(
    recruits([
      {
        ...{ id: 1, unit: "archers", needed: 2, wait: WaitReason.RESOURCES },
        missing: [{ good: "timber", amount: 1_000n }],
      },
    ]),
  );
  await click("Stock");
  expect(screen.getByRole("region", { name: "Economy" }).textContent).toContain(
    "training Archers in Vienna",
  );
});

test("the page of a province tells of a blockade", async () => {
  await open();
  const view = { ...(fake.getState().view as View), blockades: [blockade("vienna", "bavaria")] };
  await act(async () => fake.set({ view }));
  expect(screen.getByRole("region", { name: "Blockade" }).textContent).toBe(
    "BlockadeBavaria blockades the port of Vienna.Nothing passes through the port: no goods, no supply and no repairs.",
  );
});

test("the page of a province tells of its siege and its occupation", async () => {
  await open();
  const see = (changes: Partial<View>) =>
    act(async () => fake.set({ view: { ...(fake.getState().view as View), ...changes } }));
  expect(screen.queryByRole("region", { name: "Siege" })).toBeNull();
  const sieges = new Map([
    ["a", siege({ province: "vienna", besieger: "bavaria", progress: 60 })],
    ["b", siege({ province: "graz", besieger: "bavaria" })],
  ]);
  await see({ sieges });
  expect(screen.getByRole("region", { name: "Siege" }).textContent).toBe(
    "SiegeBavaria besieges Vienna.10% done. The siege stands still.",
  );
  await see({
    sieges: new Map(),
    occupations: new Map([
      ["vienna", occupation({ province: "vienna", nation: "bavaria", transferTick: 310 })],
    ]),
  });
  expect(screen.getByRole("region", { name: "Siege" }).textContent).toBe(
    "SiegeBavaria occupies Vienna.You lose the province in 1 min.Until it is free again, no work goes on here.",
  );
  await see({
    occupations: new Map([
      ["vienna", occupation({ province: "vienna", nation: "bavaria", occupying: true })],
    ]),
  });
  expect(screen.getByRole("region", { name: "Siege" }).textContent).toContain("You occupy Vienna.");
  await see({ occupations: new Map([["graz", occupation({ province: "graz" })]]) });
  expect(screen.queryByRole("region", { name: "Siege" })).toBeNull();
});

test("the first unit is on its way until the view has it, and so is its end", async () => {
  await open();
  choose("archers");
  await click("Train");
  await act(async () => fake.answer({ status: "accepted", tick: 11 }));
  const sent = "Archers: sent, not yet in the queue.";
  expect(training().textContent).toContain(sent);
  expect(training().textContent).not.toContain("No unit is being trained.");
  act(() => fake.show(recruits([{ id: 1, unit: "archers", needed: 2 }]), 11));
  expect(training().textContent).not.toContain(sent);
  await click("Cancel Archers");
  await act(async () => fake.answer({ status: "accepted", tick: 12 }));
  expect(training().textContent).toContain("Cancelling…");
  await click("Cancel Archers");
  expect(fake.sent).toHaveLength(2);
  act(() => fake.show(recruits(), 12));
  expect(training().textContent).toContain("No unit is being trained.");
});
