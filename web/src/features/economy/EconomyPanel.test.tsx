import { create } from "@bufbuild/protobuf";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { Profiler, StrictMode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "../../game/bridge";
import { ApiError, request } from "../../net/api";
import {
  BuildingLimit,
  CommandResultCode,
  Connection,
  FlowReason,
  HungerStage,
  OccupationSchema,
  SolvencyStage,
  WaitReason,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome } from "../../net/matchStore";
import type { Economy, View } from "../../net/view";
import { usePanels } from "../panel/usePanels";
import { EconomyPanel } from "./EconomyPanel";
import { economy, FakeStore, province, sentCatalogue } from "./testEconomy";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

let fake: FakeStore;
let bridge: EventBridge;
let input: boolean[];

beforeEach(() => {
  vi.mocked(request).mockResolvedValue(sentCatalogue);
  fake = new FakeStore();
  bridge = new EventBridge();
  input = [];
  bridge.on("inputEnabled", (enabled) => input.push(enabled), new AbortController().signal);
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const button = (name: string | RegExp) => screen.getByRole("button", { name });
const click = async (name: string | RegExp) => act(async () => fireEvent.click(button(name)));
const show = (next: Economy | null, tick?: number) => act(() => fake.show(next, tick));
const answer = (outcome?: CommandOutcome) => act(async () => fake.answer(outcome));
const change = (label: string, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
const refusal = (code: CommandResultCode): CommandOutcome => ({
  status: "rejected",
  code,
  tick: 1,
});
const text = () => screen.getByRole("region", { name: "Economy" }).textContent;

const Screen = () => <EconomyPanel store={fake.store} bridge={bridge} panels={usePanels()} />;

/** Opens the panel at a page. */
async function open(first: Economy, page?: string) {
  fake.show(first);
  render(<Screen />, { wrapper: StrictMode });
  await click("Economy");
  if (page) {
    await click(page);
  }
}

test("there is a button once the nation has an economy", async () => {
  render(<Screen />);
  expect(screen.queryByRole("button")).toBeNull();
  show(economy());
  expect(button("Economy").getAttribute("aria-expanded")).toBe("false");
  show(null);
  expect(screen.queryByRole("button")).toBeNull();
});

test("the panel takes the focus and the input of the map, and gives both back", async () => {
  await open(economy());
  expect(document.activeElement).toBe(screen.getByRole("heading", { name: "Economy" }));
  expect(input.at(-1)).toBe(false);
  input.length = 0;
  bridge.emit("ready"); // The map had not loaded yet.
  expect(input).toEqual([false]);
  fireEvent.keyDown(window, { key: "a" });
  expect(screen.queryByRole("region")).not.toBeNull();
  fireEvent.keyDown(window, { key: "Escape" });
  expect(screen.queryByRole("region")).toBeNull();
  expect(document.activeElement).toBe(button("Economy"));
  expect(input).toEqual([false, true]);
  bridge.emit("ready");
  expect(input).toHaveLength(2);

  await click("Economy");
  await click("Close");
  expect(screen.queryByRole("region")).toBeNull();
  await click("Economy");
  await click("Economy");
  expect(screen.queryByRole("region")).toBeNull();
});

test("is drawn again only when the economy changes", async () => {
  const drawn = vi.fn();
  const same = economy();
  fake.show(same);
  render(
    <Profiler id="panel" onRender={drawn}>
      <Screen />
    </Profiler>,
  );
  await click("Economy");
  await act(async () => {});
  drawn.mockClear();
  show(same, 11);
  show(same, 12);
  expect(drawn).not.toHaveBeenCalled();
  show(economy(), 13);
  expect(drawn).toHaveBeenCalledTimes(1);
});

test("shows the stock with its flows, and what waits for more", async () => {
  await open(
    economy({
      flows: [
        { good: "grain", reason: FlowReason.EXTRACTION, gained: 5_000n },
        { good: "grain", reason: FlowReason.CONSUMPTION, lost: 8_000n },
        { good: "timber", reason: FlowReason.TRADE, gained: 1_000n, lost: 3_000n },
        { good: "tea", reason: 99 as FlowReason, gained: 70n },
      ],
      provinces: [
        province({
          buildings: [{ building: "sawmill", limit: BuildingLimit.INPUT, lacking: "timber" }],
          queue: [
            {
              id: 1,
              building: "grain_farm",
              good: "grain",
              needed: 20,
              wait: WaitReason.RESOURCES,
              missing: [
                { good: "", amount: 1n },
                { good: "timber", amount: 1n },
              ],
            },
          ],
          masterTraining: { workers: 1, wait: WaitReason.HUNGER, missing: [] },
          artisanTraining: {
            workers: 1,
            wait: WaitReason.RESOURCES,
            missing: [{ good: "paper", amount: 1_000n }],
          },
        }),
      ],
    }),
  );
  const rows = screen.getAllByRole("row").slice(1);
  expect(rows.map((row) => row.textContent)).toEqual([
    "GrainTaken from the land +5Used by the people −812.5−3",
    "PaperToo little for: training artisans in Vienna00",
    "TeaOther +0.070+0.07",
    "TimberTrade +1, −3Too little for: Sawmill in Vienna and building Grain farm in Vienna100−2",
  ]);
  await click("Budget");
  expect(text()).toContain("Too little money for: building Grain farm in Vienna");
});

test("shows what the wagons and ships carried", async () => {
  await open(economy({ transport: { landUsed: 12_500n, land: 70_000n, sea: 100_000n } }));
  const section = screen.getByRole("region", { name: "Transport" });
  expect(section.textContent).toContain("Over land: 12.5 of 70 carried in the last minute.");
  expect(section.textContent).toContain("Over sea: 0 of 100 carried in the last minute.");
  show(economy({ stock: [], flows: [], provinces: [], transport: { land: 40_000n } }), 11);
  expect(text()).toContain("The nation has no goods.");
  expect(text()).toContain("Over land: 0 of 40");
});

test("shows how a province is connected", async () => {
  await open(economy({ provinces: [province({ connection: Connection.BLOCKADED })] }), "Provinces");
  expect(screen.getByText("Cut off: a port on the way is blockaded.").className).toBe("blocked");
  show(economy({ provinces: [province({ connection: Connection.LAND })] }), 11);
  expect(screen.getByText("Connected to the capital by land.").className).toBe("");
});

test("a nation without anything", async () => {
  await open(economy({ stock: [], flows: [], provinces: [] }));
  expect(text()).toContain("The nation has no goods.");
  await click("Provinces");
  expect(text()).toContain("The nation has no provinces.");
});

test("shows the budget, and counts down to bankruptcy in whole minutes", async () => {
  await open(economy(), "Budget");
  expect(text()).toContain("StateSolventMoney1,000 ducatsDebt0 ducats");
  expect(text()).toContain("Last minute+3.5 ducatsTaxes +4Upkeep −0.5");
  expect(document.querySelector(".blocked")).toBeNull();
  const ruined = economy({
    finances: { debt: 900_000n, stage: SolvencyStage.INSOLVENT, bankruptTick: 18_610 },
  });
  show(ruined, 10);
  expect(text()).toContain("Bankrupt in 1 h 2 min");
  expect(text()).toContain("If that is not enough, you lose the game.");
  expect(text()).toContain("construction and training stand still");
  show(ruined, 20_000);
  expect(text()).toContain("Bankrupt in 0 min");
  act(() => fake.set({ view: null }));
  expect(screen.queryByRole("region")).toBeNull();
});

test("shows what each building made and what holds it up", async () => {
  await open(
    economy({
      provinces: [
        province({
          buildings: [
            {
              building: "grain_farm",
              good: "grain",
              share: 500,
              limit: BuildingLimit.LABOUR,
              made: [{ good: "grain", amount: 2_500n }],
            },
            { building: "sawmill", limit: BuildingLimit.INPUT, lacking: "timber" },
            { building: "unheard_of", limit: BuildingLimit.NEW },
          ],
        }),
      ],
    }),
    "Provinces",
  );
  const production = screen.getByRole("heading", { name: "Production" })
    .parentElement as HTMLElement;
  const [farm, mill, other] = within(production)
    .getAllByRole("listitem")
    .map((item) => item.textContent);
  expect(farm).toContain("Grain farmMade 2.5 grain in the last minute (50% of full output).");
  expect(farm).toContain("too little labour left");
  expect(farm).toContain("At most 5 grain a minute from 2 labour. Upkeep: 0.05 ducats a minute.");
  expect(mill).toContain("Held up: there is too little timber.");
  expect(mill).not.toContain("Made");
  expect(other).toBe("unheard ofNew. It starts work within a minute.");
});

test("the player chooses a province, and sees which have trouble", async () => {
  const both = economy({
    provinces: [
      province(),
      province({
        province: "graz",
        buildings: [],
        queue: [{ id: 1, building: "sawmill", needed: 30, wait: WaitReason.INSOLVENT }],
      }),
    ],
  });
  await open(both, "Provinces");
  const select = screen.getByLabelText("Province") as HTMLSelectElement;
  expect([...select.options].map((option) => option.text)).toEqual(["Graz (1 held up)", "Vienna"]);
  expect(select.value).toBe("graz");
  expect(text()).toContain("There are no buildings yet.");
  change("Province", "vienna");
  expect(text()).toContain("Grain farm");
  // The choice outlives a look at another page, and a lost province gives way to another.
  await click("Stock");
  await click("Provinces");
  expect((screen.getByLabelText("Province") as HTMLSelectElement).value).toBe("vienna");
  show(economy({ provinces: [province({ province: "graz" })] }));
  expect((screen.getByLabelText("Province") as HTMLSelectElement).value).toBe("graz");
});

test("shows the workers and why they do less than they could", async () => {
  await open(
    economy({
      provinces: [
        province({
          artisans: 1_000n,
          hunger: HungerStage.HUNGRY,
          unfed: 250,
          wanting: 1000,
          labourLostToHunger: 2_000n,
          labourLostToWants: 500n,
          artisanTraining: { workers: 3, wait: WaitReason.HUNGER },
          masterTraining: { workers: 1 },
        }),
      ],
    }),
    "Provinces",
  );
  expect(text()).toContain(
    "Laborers8Artisans1Masters0Labour8 a minute. 2 was used in the last one.",
  );
  expect(text()).toContain(
    "hungry and work less. 25% of their food was missing. Without hunger they would do 2 more",
  );
  expect(text()).toContain(
    "lacked 100% of their luxuries. With all of them they would do 0.5 more labour.",
  );
  expect(text()).toContain("Artisans still to train: 3. Waits: the people are hungry.");
  expect(text()).toContain("Masters still to train: 1. Goes on.");
  show(economy({ provinces: [province({ wanting: 500 })] }));
  expect(text()).toContain("lacked 50% of their luxuries.");
  expect(text()).not.toContain("With all of them");
});

test("trains workers", async () => {
  const ordered = (workers: number) =>
    economy({ provinces: [province({ artisanTraining: { workers } })] });
  await open(ordered(3), "Provinces");
  const artisans = screen.getByLabelText("Laborers to train as artisans") as HTMLInputElement;
  const masters = screen.getByLabelText("Artisans to train as masters") as HTMLInputElement;
  expect([artisans.value, masters.value]).toEqual(["3", "0"]);
  expect(artisans.getAttribute("aria-describedby")).toBeTruthy();
  expect(text()).toContain("20 ducats and 1 paper each");
  show(ordered(2)); // One is trained.
  expect(artisans.value).toBe("2");

  change("Artisans to train as masters", "4");
  await click("Set training");
  expect(fake.sent).toEqual([
    { case: "trainWorkers", value: { province: "vienna", artisans: 2, masters: 4 } },
  ]);
  expect(text()).toContain("Sent: 2 artisans and 4 masters.");
  expect(screen.getByRole("status").textContent).toBe("Sent. Waiting for the server…");
  await click("Set training"); // Once is enough.
  expect(fake.sent).toHaveLength(1);
  await answer(refusal(CommandResultCode.INVALID_TARGET));
  expect(screen.getByRole("alert").textContent).toContain("The training was not changed.");
  expect(masters.value).toBe("4"); // What was typed stays for another try.
  expect(screen.getByRole("status").textContent).toBe("");

  await click("Set training");
  expect(screen.queryByRole("alert")).toBeNull();
  await answer();
  await act(async () => fake.show(ordered(2)));
  expect(masters.value).toBe("0"); // Back to what the server says.
});

const withQueue = (...ids: number[]) =>
  economy({
    provinces: [
      province({
        freeSlots: 5,
        queue: ids.map((id, i) => ({
          id,
          building: id === 2 ? "sawmill" : "grain_farm",
          good: id === 2 ? "" : "grain",
          done: i === 0 ? 3 : 0,
          needed: 20,
          paid: i === 0,
          wait: i === 0 ? WaitReason.UNSPECIFIED : WaitReason.TURN,
        })),
      }),
    ],
  });

test("shows the construction queue, and moves and cancels orders", async () => {
  await open(withQueue(1, 2, 3), "Provinces");
  expect(text()).toContain("5 of 8 places for buildings are free.");
  expect(text()).toContain("Grain farm3 of 20 min done. Goes on.");
  expect(text()).toContain("Sawmill0 of 20 min done. Waits for its turn.");
  const bar = screen.getAllByRole("progressbar")[0] as HTMLProgressElement;
  expect([bar.value, bar.max, bar.getAttribute("aria-label")]).toEqual([
    3,
    20,
    "Progress of Grain farm",
  ]);

  await click("Build Sawmill earlier");
  expect(text()).toContain("Moving…");
  await click("Build Sawmill later"); // Not while another order for it is under way.
  await click("Cancel Sawmill");
  expect(fake.sent).toEqual([
    { case: "moveConstruction", value: { province: "vienna", construction: 2, position: 0 } },
  ]);
  await answer();
  show(withQueue(2, 1, 3));
  await click("Build Sawmill later");
  expect(fake.sent[1]).toEqual({
    case: "moveConstruction",
    value: { province: "vienna", construction: 2, position: 1 },
  });
  await answer(refusal(CommandResultCode.INVALID_TARGET));
  expect(screen.getByRole("alert").textContent).toContain("The order was not moved.");

  button("Cancel Sawmill").focus();
  await click("Cancel Sawmill");
  expect(fake.sent[2]).toEqual({
    case: "cancelConstruction",
    value: { province: "vienna", construction: 2 },
  });
  expect(text()).toContain("Cancelling…");
  await answer();
  // The button is gone with its entry, so the focus goes to the heading.
  show(withQueue(1, 3));
  expect(document.activeElement).toBe(screen.getByRole("heading", { name: "Construction" }));
});

test("the focus stays where the player put it when an entry goes away", async () => {
  await open(withQueue(1, 2), "Provinces");
  button("Cancel Sawmill").focus();
  button("Close").focus();
  show(withQueue(1));
  expect(document.activeElement).toBe(button("Close"));
});

test("orders a building", async () => {
  await open(economy(), "Provinces");
  expect(text()).toContain("Nothing is being built.");
  const select = screen.getByLabelText("New building") as HTMLSelectElement;
  expect([...select.options].map((option) => option.text)).toEqual([
    "Choose a building",
    "Crop farm",
    "Grain farm",
    "Sawmill",
  ]);
  await act(async () => fireEvent.submit(select.form as HTMLFormElement)); // Nothing is chosen.
  expect(fake.sent).toEqual([]);

  change("New building", "grain_farm");
  expect(screen.queryByLabelText("Good to extract")).toBeNull();
  expect(text()).toContain(
    "Costs 80 ducats and 5 timber and takes 20 minutes. At most 5 grain a minute from 2 labour. Upkeep: 0.05 ducats a minute.",
  );
  change("New building", "crop_farm");
  expect(text()).toContain("Costs 100 ducats and takes 1 minute. At most 1 silk a minute");
  change("Good to extract", "tea");
  expect(text()).toContain("At most 2 tea a minute");
  await click("Add to the queue");
  expect(fake.sent).toEqual([
    { case: "queueBuilding", value: { province: "vienna", building: "crop_farm", good: "tea" } },
  ]);
  // The order shows as sent, and not as part of the queue.
  expect(text()).toContain("Crop farm (tea): sent, not yet in the queue.");
  expect(text()).not.toContain("Nothing is being built.");
  await answer(refusal(CommandResultCode.INVALID_TARGET));
  expect(screen.getByRole("alert").textContent).toContain("has no place for it any more");
  expect(select.value).toBe("crop_farm");

  await click("Add to the queue");
  await answer();
  expect(select.value).toBe("");
  change("New building", "sawmill");
  await click("Add to the queue");
  expect(fake.sent[2]).toEqual({
    case: "queueBuilding",
    value: { province: "vienna", building: "sawmill", good: "" },
  });
  // Closing the panel does not take the order back, and its answer harms nobody.
  await click("Close");
  await answer(refusal(CommandResultCode.NOT_ABLE));
  expect(screen.queryByRole("alert")).toBeNull();
});

test("a choice that goes away is no longer chosen", async () => {
  await open(economy(), "Provinces");
  change("New building", "sawmill");
  show(economy({ provinces: [province({ canBuild: [{ building: "road" }] })] }));
  expect((screen.getByLabelText("New building") as HTMLSelectElement).value).toBe("");
});

test("says why nothing can be built", async () => {
  await open(economy({ provinces: [province({ freeSlots: 0 })] }), "Provinces");
  expect(text()).toContain("Nothing can be added, because every place is taken.");
  show(economy({ provinces: [province({ canBuild: [] })] }));
  expect(text()).toContain("This province has no place for any building.");
});

test("says so when the view is old", async () => {
  await open(economy());
  expect(text()).not.toContain("There is no connection.");
  act(() => fake.set({ stale: true }));
  expect(text()).toContain("There is no connection.");
});

test("works by keys while the names are missing, and loads them again", async () => {
  vi.mocked(request).mockRejectedValue(new ApiError("internal"));
  await open(economy(), "Provinces");
  expect(screen.getByRole("alert").textContent).toContain("could not be loaded");
  expect((screen.getByLabelText("Province") as HTMLSelectElement).selectedOptions[0]?.text).toBe(
    "vienna",
  );
  change("New building", "grain_farm");
  expect(text()).not.toContain("Costs");
  expect(
    screen.getByLabelText("Laborers to train as artisans").getAttribute("aria-describedby"),
  ).toBeNull();
  vi.mocked(request).mockResolvedValue(sentCatalogue);
  await click("Try again");
  expect(screen.queryByRole("alert")).toBeNull();
  expect(text()).toContain("Costs 80 ducats");
});

const surveyed = (changes: Parameters<typeof province>[0]) =>
  economy({ provinces: [province(changes)] });

test("orders a survey, follows it and cancels it", async () => {
  await open(surveyed({}), "Provinces");
  expect(text()).toContain("The province has not been surveyed.");
  expect(text()).toContain("It costs 100 ducats and takes 30 minutes.");
  expect(text()).not.toContain("Known deposits");

  button("Survey the province").focus();
  await click("Survey the province");
  await click("Survey the province"); // Once is enough.
  expect(fake.sent).toEqual([{ case: "prospectProvince", value: { province: "vienna" } }]);
  expect(text()).toContain("Sent…");
  await answer(refusal(CommandResultCode.INVALID_TARGET));
  expect(screen.getByRole("alert").textContent).toContain("No survey was ordered.");

  show(surveyed({ survey: { done: 3, needed: 30 } }));
  // The button is gone, so the focus goes to the heading.
  expect(document.activeElement).toBe(screen.getByRole("heading", { name: "Prospecting" }));
  expect(text()).toContain("3 of 30 min done. Goes on.");
  const bar = screen.getByRole("progressbar", {
    name: "Progress of the survey",
  }) as HTMLProgressElement;
  expect([bar.value, bar.max]).toEqual([3, 30]);

  button("Close").focus();
  await click("Cancel survey");
  await click("Cancel survey");
  expect(fake.sent[1]).toEqual({ case: "cancelProspecting", value: { province: "vienna" } });
  expect(fake.sent).toHaveLength(2);
  expect(text()).toContain("Cancelling…");
  await answer(refusal(CommandResultCode.INVALID_TARGET));
  expect(screen.getByRole("alert").textContent).toContain("The survey is finished");
  show(surveyed({}));
  expect(document.activeElement).toBe(button("Close"));
});

test("says why a survey waits", async () => {
  const waiting = surveyed({
    survey: { needed: 30, wait: WaitReason.RESOURCES, missing: [{ good: "", amount: 40_000n }] },
  });
  await open(waiting, "Provinces");
  expect(text()).toContain("0 of 30 min done. Waits: 40 ducats missing.");
  expect((screen.getByLabelText("Province") as HTMLSelectElement).options[0]?.text).toBe(
    "Vienna (1 held up)",
  );
  await click("Budget");
  expect(text()).toContain("Too little money for: surveying Vienna");
});

test("shows what the nation knows of the ground", async () => {
  await open(
    surveyed({
      survey: { finished: true },
      deposits: [
        { good: "silk", column: 3, row: 4, used: true },
        { good: "tea", column: 5, row: 6, underground: true },
      ],
    }),
    "Provinces",
  );
  expect(text()).toContain("The province has been surveyed. Known deposits");
  expect(text()).toContain("Silk: in use. Column 3, row 4");
  expect(text()).toContain("Tea: not in use. Column 5, row 6");
  expect(screen.queryByRole("button", { name: "Survey the province" })).toBeNull();
  show(surveyed({ survey: { finished: true }, deposits: [{ good: "silk" }] }));
  expect(text()).toContain("The survey found no minerals.");
});

test("offers a survey while the costs are missing", async () => {
  vi.mocked(request).mockRejectedValue(new ApiError("internal"));
  await open(surveyed({}), "Provinces");
  expect(button("Survey the province")).toBeTruthy();
  expect(text()).not.toContain("It costs");
  vi.mocked(request).mockResolvedValue({ ...sentCatalogue, survey_minutes: 1 });
  await click("Try again");
  expect(text()).toContain("takes 1 minute.");
});

const twoProvinces = (graz: Parameters<typeof province>[0], vienna = {}) =>
  economy({
    provinces: [
      province({ connection: Connection.CAPITAL, ...vienna }),
      province({ province: "graz", connection: Connection.LAND, ...graz }),
    ],
  });
const capital = () => screen.getByRole("region", { name: "Capital" });

test("moves the capital, follows the move and cancels it", async () => {
  await open(twoProvinces({}), "Provinces"); // Graz comes first.
  expect(capital().textContent).toContain("It costs 500 ducats and takes 12 hours.");
  button("Move the capital here").focus();
  await click("Move the capital here");
  await click("Move the capital here"); // Once is enough.
  expect(fake.sent).toEqual([{ case: "moveCapital", value: { province: "graz" } }]);
  expect(capital().textContent).toContain("Sent…");
  await answer(refusal(CommandResultCode.INVALID_TARGET));
  expect(screen.getByRole("alert").textContent).toContain("The capital does not move.");
  expect(capital().textContent).not.toContain("Sent…");

  // Between the answer and the view that shows the move, the page does not look as if nothing had been ordered.
  await click("Move the capital here");
  expect(fake.sent).toHaveLength(2);
  await answer({ status: "accepted", tick: 11 });
  expect(capital().textContent).toContain("Sent…");
  await click("Move the capital here");
  expect(fake.sent).toHaveLength(2);
  await act(async () => fake.show(twoProvinces({ capitalMove: { done: 3, needed: 720 } }), 11));
  expect(document.activeElement).toBe(screen.getByRole("heading", { name: "Capital" }));
  expect(capital().textContent).toContain("moving here: 3 of 720 min done. Goes on.");
  const bar = screen.getByRole("progressbar", {
    name: "Progress of the move",
  }) as HTMLProgressElement;
  expect([bar.value, bar.max]).toEqual([3, 720]);
  expect(screen.queryByRole("button", { name: "Move the capital here" })).toBeNull();

  await click("Cancel the move");
  await click("Cancel the move");
  expect(fake.sent[2]).toEqual({ case: "cancelCapitalMove", value: {} });
  expect(fake.sent).toHaveLength(3);
  await answer({ status: "accepted", tick: 12 });
  expect(capital().textContent).toContain("Cancelling…");
  await act(async () => fake.show(twoProvinces({}), 12));
  expect(capital().textContent).not.toContain("Cancelling…");
  expect(button("Move the capital here").getAttribute("aria-disabled")).toBe("false");
});

test("says where the capital is and where it goes", async () => {
  await open(twoProvinces({}), "Provinces");
  change("Province", "vienna");
  expect(capital().textContent).toBe("CapitalThis is the capital of your nation.");
  show(
    twoProvinces({
      capitalMove: {
        needed: 720,
        wait: WaitReason.RESOURCES,
        missing: [{ good: "", amount: 40_000n }],
      },
    }),
  );
  expect(capital().textContent).toContain("The capital is moving to Graz.");
  change("Province", "graz");
  expect(capital().textContent).toContain("0 of 720 min done. Waits: 40 ducats missing.");
  expect((screen.getByLabelText("Province") as HTMLSelectElement).options[0]?.text).toBe(
    "Graz (1 held up)",
  );
  await click("Budget");
  expect(text()).toContain("Too little money for: moving the capital to Graz");
});

test("offers a move while the costs are missing", async () => {
  vi.mocked(request).mockRejectedValue(new ApiError("internal"));
  await open(twoProvinces({}), "Provinces");
  expect(button("Move the capital here")).toBeTruthy();
  expect(capital().textContent).not.toContain("It costs");
  vi.mocked(request).mockResolvedValue({ ...sentCatalogue, capital_move_minutes: 1 });
  await click("Try again");
  expect(capital().textContent).toContain("takes 1 minute.");
});

test("does not offer a move to an occupied province", async () => {
  await open(twoProvinces({}), "Provinces");
  const view = fake.getState().view as View;
  const occupied = (occupying: boolean) =>
    act(() => {
      const occupation = create(OccupationSchema, {
        province: "graz",
        nation: "venice",
        occupying,
      });
      fake.set({ view: { ...view, occupations: new Map([["graz", occupation]]) } });
    });
  occupied(false);
  expect(capital().textContent).toContain("while another nation occupies the province");
  expect(screen.queryByRole("button", { name: "Move the capital here" })).toBeNull();
  occupied(true); // By the own nation, as before the province changes hands.
  expect(button("Move the capital here")).toBeTruthy();
});

// The server answers an order before it sends the view with its effect.
const SENT = "Sent. Waiting for the server…";
const status = () => screen.getByRole("status").textContent;

test("the first building is on its way until the view has it in the queue", async () => {
  await open(economy(), "Provinces");
  change("New building", "sawmill");
  await click("Add to the queue");
  await answer({ status: "accepted", tick: 12 });
  const sent = "Sawmill: sent, not yet in the queue.";
  expect(text()).toContain(sent);
  expect(text()).not.toContain("Nothing is being built.");
  expect(status()).toBe(SENT);
  show(economy(), 11); // It was on its way already.
  expect(text()).toContain(sent);
  await click("Close");
  await click("Economy");
  await click("Provinces");
  expect(text()).toContain(sent);
  show(withQueue(2), 12);
  expect(text()).not.toContain(sent);
  expect(button("Cancel Sawmill").getAttribute("aria-disabled")).toBe("false");
  expect(status()).toBe("");
});

test("a building that the server refuses is not on its way", async () => {
  await open(economy(), "Provinces");
  change("New building", "sawmill");
  await click("Add to the queue");
  await answer(refusal(CommandResultCode.NOT_ABLE));
  expect(text()).toContain("Nothing is being built.");
  expect(status()).toBe("");
});

test("two buildings are on their way, each until the view has it", async () => {
  await open(economy(), "Provinces");
  for (const building of ["sawmill", "grain_farm"]) {
    change("New building", building);
    await click("Add to the queue");
  }
  await answer({ status: "accepted", tick: 11 });
  await answer({ status: "accepted", tick: 12 });
  expect(text()).toContain("Sawmill: sent, not yet in the queue.");
  expect(text()).toContain("Grain farm: sent, not yet in the queue.");
  show(withQueue(2), 11);
  expect(text()).not.toContain("Sawmill: sent, not yet in the queue.");
  expect(text()).toContain("Grain farm: sent, not yet in the queue.");
  show(withQueue(2, 1), 12);
  expect(text()).not.toContain("not yet in the queue");
});

test.each([
  ["moved", "Build Sawmill earlier", "Moving…", [2, 1, 3]],
  ["cancelled", "Cancel Sawmill", "Cancelling…", [1, 3]],
])(
  "an entry that is %s takes no other order until the view shows it",
  async (_, name, words, after) => {
    await open(withQueue(1, 2, 3), "Provinces");
    await click(name);
    await answer();
    expect(text()).toContain(words);
    await click("Build Sawmill later");
    await click("Cancel Sawmill");
    expect(fake.sent).toHaveLength(1);
    show(withQueue(...after), 11);
    expect(text()).not.toContain(words);
  },
);

test("the numbers of a training do not jump back before the view has them", async () => {
  const ordered = (workers: number) =>
    economy({ provinces: [province({ artisanTraining: { workers } })] });
  await open(ordered(3), "Provinces");
  const artisans = screen.getByLabelText("Laborers to train as artisans") as HTMLInputElement;
  change("Laborers to train as artisans", "5");
  await click("Set training");
  await answer();
  expect(artisans.value).toBe("5");
  expect(text()).toContain("Sent: 5 artisans and 0 masters.");
  await click("Set training");
  expect(fake.sent).toHaveLength(1);
  await act(async () => fake.show(ordered(5), 11));
  expect(artisans.value).toBe("5");
  expect(text()).not.toContain("Sent: ");
  await act(async () => fake.show(ordered(4), 12));
  expect(artisans.value).toBe("4"); // The field follows the view again.
});

test("a survey is on its way until the view shows it, and so is its end", async () => {
  const survey = { done: 0, needed: 30 };
  await open(economy(), "Provinces");
  await click("Survey the province");
  await answer();
  const prospecting = screen.getByRole("region", { name: "Prospecting" });
  expect(prospecting.textContent).toContain("Sent…");
  await click("Survey the province");
  expect(fake.sent).toHaveLength(1);
  show(economy({ provinces: [province({ survey })] }), 11);
  await click("Cancel survey");
  await answer({ status: "accepted", tick: 12 });
  expect(prospecting.textContent).toContain("Cancelling…");
  await click("Cancel survey");
  expect(fake.sent).toHaveLength(2);
  show(economy(), 12);
  expect(button("Survey the province").getAttribute("aria-disabled")).toBe("false");
});

test("the move of the capital is still on its way after the panel was closed", async () => {
  await open(twoProvinces({}), "Provinces");
  await click("Move the capital here");
  await click("Close");
  await answer();
  await click("Economy");
  await click("Provinces");
  expect(capital().textContent).toContain("Sent…");
  await click("Move the capital here");
  expect(fake.sent).toHaveLength(1);
});
