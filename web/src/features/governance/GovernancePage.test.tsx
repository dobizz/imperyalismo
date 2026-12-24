import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "../../game/bridge";
import type { OverlayArea } from "../../game/overlayLooks";
import { request } from "../../net/api";
import type { View } from "../../net/view";
import { EconomyPanel } from "../economy/EconomyPanel";
import { FakeStore, province } from "../economy/testEconomy";
import { usePanels } from "../panel/usePanels";
import { governedView, hexOf, sentGovernance, sentProvinces } from "./testGovernance";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

let fake: FakeStore;
let bridge: EventBridge;
let overlays: (readonly OverlayArea[])[];
let picking: boolean[];

beforeEach(() => {
  vi.mocked(request).mockResolvedValue(sentGovernance);
  fake = new FakeStore();
  bridge = new EventBridge();
  overlays = [];
  picking = [];
  const { signal } = new AbortController();
  bridge.on("overlay", (areas) => overlays.push(areas), signal);
  bridge.on("picking", (on) => picking.push(on), signal);
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const button = (name: string) => screen.getByRole("button", { name });
const click = async (name: string) => act(async () => fireEvent.click(button(name)));
const region = (name: string) => screen.getByRole("region", { name });
const see = (view: View) => act(() => fake.set({ view }));
const choose = (province: string) =>
  fireEvent.change(screen.getByLabelText("Province to add"), { target: { value: province } });
const tap = (hex: number, second = false) =>
  act(async () => bridge.emit("hexClicked", { hex, second, own: [], add: false, touch: false }));

let panels: ReturnType<typeof usePanels>;
function Screen() {
  panels = usePanels();
  return <EconomyPanel store={fake.store} bridge={bridge} panels={panels} />;
}

async function open(view: View = governedView()) {
  fake.set({ view });
  render(<Screen />, { wrapper: StrictMode });
  await click("Economy");
  await click("Governance");
}

const facts = (name: string) =>
  [...region(name).querySelectorAll("dd")].map((dd) => dd.textContent);

test("says that all is well, and what helps", async () => {
  await open();
  expect(facts("Summary")).toEqual([
    "32 of a capacity of 100",
    "0%",
    "100%",
    "100%",
    "Does not rise",
  ]);
  expect(region("Summary").textContent).toContain("All is well. There is room for 68 points");
  expect(region("Summary").textContent).toContain("a governor's seat adds 25 to the capacity");
});

test("says what overextension does", async () => {
  await open(
    governedView({
      governance: {
        load: 126,
        capacity: 100,
        overextensionPercent: 26,
        taxEfficiencyPercent: 74,
        armyUpkeepPercent: 113,
      },
      provinces: [province({ province: "graz", unrestPerHour: 2 })],
    }),
  );
  expect(facts("Summary").at(-1)).toBe("+2 an hour in every province");
  expect(region("Summary").textContent).toContain(
    "26 points over its capacity. Less tax comes in, the army and navy cost more, and unrest grows.",
  );
});

test("says so if the load is over by too little to matter", async () => {
  await open(
    governedView({
      governance: { load: 201, capacity: 200, taxEfficiencyPercent: 100 },
    }),
  );
  expect(region("Summary").textContent).toContain("too little to matter");
});

test("says so if the server tells nothing of governance", async () => {
  await open(governedView({ governance: undefined }));
  expect(screen.getByText("The server has not said how the nation is governed.")).toBeDefined();
});

test("lists the provinces with the greatest load first, with their unrest", async () => {
  await open(
    governedView({
      provinces: [
        ...sentProvinces(),
        province({
          province: "brno",
          loadBase: 10,
          loadCulture: 5,
          loadPopulation: 20,
          unrest: 40,
          unrestPerHour: 3,
        }),
        province({ province: "linz", loadBase: 10, unrest: 12, unrestPerHour: -5 }),
      ],
    }),
  );
  const items = within(region("Load by province")).getAllByRole("listitem");
  expect(items.map((item) => item.querySelector("strong")?.textContent)).toEqual([
    "Brno: load 35",
    "Vienna (capital): load 18",
    "Graz: load 14",
    "Linz: load 10",
  ]);
  expect(items[0]?.textContent).toContain("base 10, people 20, distance 0, new 0, culture 5");
  expect(items[0]?.textContent).toContain("rising by 3 an hour");
  expect(items[0]?.textContent).toContain("rebels in about 20 hours");
  expect(items[1]?.textContent).toContain("The capital never rebels");
  expect(items[2]?.textContent).toContain("Unrest 0 of 100.");
  expect(items[3]?.textContent).toContain("falling by 5 an hour");
});

test("says that a nation without provinces has none", async () => {
  await open(governedView({ provinces: [] }));
  expect(screen.getByText("The nation has no provinces.")).toBeDefined();
});

test("estimates what a province of others would add, with the people that the player sets", async () => {
  await open();
  const select = screen.getByLabelText("Province to add");
  expect([...select.querySelectorAll("option")].map((o) => o.textContent)).toEqual([
    "Choose one",
    "Brno",
    "Linz",
  ]);
  choose("brno");
  // 10 rows from Vienna is 2 points, and Czech is not the culture of Austria.
  const add = region("Add a province");
  expect(add.textContent).toContain(
    "It would add 31 points of load: base 10, people 4, distance 2, new 10, culture 5.",
  );
  const row = (name: string) =>
    within(within(add).getByRole("table")).getByRole("row", { name: new RegExp(`^${name}`) })
      .textContent;
  expect(row("Load")).toBe("Load3263");
  expect(row("Taxes")).toBe("Taxes that come in100%100%");

  const people = screen.getByLabelText("People there");
  fireEvent.change(people, { target: { value: "80" } });
  expect(row("Load")).toBe("Load32139");
  expect(row("Overextension")).toBe("Overextension0%39%");
  expect(row("Unrest")).toBe("Unrest an hour+0+3");
  fireEvent.change(people, { target: { value: "" } });
  expect(people.getAttribute("aria-invalid")).toBe("true");
  expect(within(add).queryByRole("table")).toBeNull();

  // What was typed for one province does not go to another.
  choose("linz");
  expect((screen.getByLabelText("People there") as HTMLInputElement).value).toBe("4");
  expect(add.textContent).toContain("people 4, distance 2, new 10, culture 0.");
});

test("tells that a nation without its capital measures from the new province", async () => {
  // Brno comes before Graz in the order of the keys, so distances are measured from Brno.
  await open(governedView({ provinces: [province({ province: "graz", loadBase: 10 })] }));
  choose("brno");
  expect(region("Add a province").textContent).toContain(
    "your other provinces' load changes by +2.",
  );
});

test("filters the provinces by name, and keeps the chosen one", async () => {
  await open();
  const filter = screen.getByLabelText("Filter by name");
  const options = () =>
    [...screen.getByLabelText("Province to add").querySelectorAll("option")].map(
      (o) => o.textContent,
    );
  fireEvent.change(filter, { target: { value: " LIN" } });
  expect(options()).toEqual(["Choose one", "Linz"]);
  choose("linz");
  fireEvent.change(filter, { target: { value: "zzz" } });
  expect(options()).toEqual(["Choose one", "Linz"]);
  choose("");
  expect(options()).toEqual(["No province has that name"]);
});

test("says so if the player knows the town of no other", async () => {
  await open(governedView({}, { towns: ["vienna", "graz"] }));
  expect(region("Add a province").textContent).toContain("no province but your own");
});

test("keeps the estimate back until the numbers have come", async () => {
  vi.mocked(request).mockResolvedValue({ ...sentGovernance, governance: undefined });
  await open();
  choose("linz");
  expect(screen.getByText("The numbers for the estimate are not there yet.")).toBeDefined();
});

test("the overlay colours the map until it is switched off, also with the panel closed", async () => {
  await open();
  expect(overlays).toEqual([]);
  await click("Load");
  expect(overlays.at(-1)?.map((area) => area.look)).toEqual([0]);
  expect(within(region("Map overlay")).getAllByRole("listitem")).toHaveLength(3);
  choose("linz");
  expect(overlays.at(-1)?.map((area) => area.look)).toEqual([0, 3]);
  expect(within(region("Map overlay")).getAllByRole("listitem")).toHaveLength(4);
  await click("Unrest");
  expect(overlays.at(-1)?.map((area) => area.look)).toEqual([0, 2, 3]);

  await click("Close");
  expect(overlays.at(-1)).not.toEqual([]);
  const sent = overlays.length;
  // A view that changes nothing of it draws nothing.
  see(governedView());
  see(governedView());
  expect(overlays).toHaveLength(sent);
  see({ ...(fake.getState().view as View), tick: 5 });
  expect(overlays).toHaveLength(sent);
  see(governedView({ provinces: sentProvinces().slice(1) }));
  expect(overlays).toHaveLength(sent + 1);
  // A map that has just loaded has missed what was said before.
  act(() => bridge.emit("ready"));
  expect(overlays).toHaveLength(sent + 2);
  expect(overlays.at(-1)).toEqual(overlays.at(-2));

  await click("Economy");
  await click("Governance");
  expect(button("Unrest").getAttribute("aria-pressed")).toBe("true");
  await click("Off");
  expect(overlays.at(-1)).toEqual([]);
});

test("chooses a province on the map", async () => {
  await open();
  await click("Choose on the map");
  expect(screen.queryByRole("region", { name: "Economy" })).toBeNull();
  expect(screen.getByRole("status").textContent).toBe("Click a province on the map.");
  expect(document.activeElement).toBe(button("Cancel"));
  expect(picking.at(-1)).toBe(true);

  await tap(hexOf("linz"), true); // The right button gives orders.
  await tap(hexOf("graz"));
  expect(screen.getByRole("status").textContent).toContain("Choose a province of others");
  await tap(hexOf("brno") + 1);
  expect(picking.at(-1)).toBe(false);
  expect((screen.getByLabelText("Province to add") as HTMLSelectElement).value).toBe("brno");
  expect(screen.queryByText("Click a province on the map.")).toBeNull();

  // Closed, it opens on the first page again.
  await click("Close");
  await click("Economy");
  expect(button("Stock").getAttribute("aria-pressed")).toBe("true");
});

test("stops choosing on the map with the button, Escape or another panel", async () => {
  await open();
  await click("Choose on the map");
  await click("Cancel");
  expect(picking.at(-1)).toBe(false);
  expect(document.activeElement).toBe(button("Economy"));

  await click("Economy");
  await click("Governance");
  await click("Choose on the map");
  fireEvent.keyDown(window, { key: "a" });
  expect(picking.at(-1)).toBe(true);
  await act(async () => fireEvent.keyDown(window, { key: "Escape" }));
  expect(picking.at(-1)).toBe(false);

  await click("Economy");
  await click("Governance");
  await click("Choose on the map");
  await act(async () => panels.show("Market"));
  expect(picking.at(-1)).toBe(false);
  expect(screen.queryByRole("button", { name: "Cancel" })).toBeNull();
});

test("counts one point and one hour in the singular", async () => {
  await open(
    governedView({
      governance: { load: 99, capacity: 100, taxEfficiencyPercent: 100 },
      provinces: [province({ province: "graz", unrest: 98, unrestPerHour: 2 })],
    }),
  );
  expect(region("Summary").textContent).toContain("room for 1 point more load");
  expect(region("Load by province").textContent).toContain("rebels in about 1 hour.");
});

test("tells by how much the others' load falls if they measure from a nearer province", async () => {
  // Brno comes before Graz, and lies where Graz measured the most from.
  await open(
    governedView({ provinces: [province({ province: "graz", loadBase: 10, loadDistance: 9 })] }),
  );
  choose("brno");
  expect(region("Add a province").textContent).toContain(
    "your other provinces' load changes by -7.",
  );
});

test("lists provinces of equal load by name", async () => {
  await open(
    governedView({
      provinces: [
        province({ province: "vienna", loadBase: 10 }),
        province({ province: "graz", loadBase: 10 }),
      ],
    }),
  );
  const items = within(region("Load by province")).getAllByRole("listitem");
  expect(items.map((item) => item.querySelector("strong")?.textContent)).toEqual([
    "Graz: load 10",
    "Vienna: load 10",
  ]);
});
