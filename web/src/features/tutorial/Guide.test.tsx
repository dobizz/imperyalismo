import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "../../game/bridge";
import { t } from "../../i18n";
import { loadEnglish, loadMessages, TEST_LANGUAGES } from "../../i18n/testLanguages";
import { ApiError, request } from "../../net/api";
import type { Intention } from "../../net/matchStore";
import { EconomyPanel } from "../economy/EconomyPanel";
import { FakeStore, sentCatalogue } from "../economy/testEconomy";
import { MarketPanel } from "../market/MarketPanel";
import { FakeResizeObserver } from "../match/testResizeObserver";
import { OrdersPanel } from "../orders/OrdersPanel";
import { usePanels } from "../panel/usePanels";
import { Guide, GuideButton } from "./Guide";
import { useProgress } from "./progress";
import { type Changes, capital, graz, tutorialView } from "./testTutorial";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

let store: FakeStore;
let ending: Error | undefined;

beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal("ResizeObserver", FakeResizeObserver);
  store = new FakeStore();
  ending = undefined;
  vi.mocked(request).mockReset();
  vi.mocked(request).mockImplementation(async (method, path) => {
    if (method === "DELETE") {
      if (ending) {
        throw ending;
      }
      return undefined;
    }
    return path === "/api/catalogue"
      ? sentCatalogue
      : { nations: [{ key: "ming", name: "Ming" }], minor: [] };
  });
});

afterEach(async () => {
  cleanup();
  await loadEnglish();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  window.localStorage.clear();
  window.history.replaceState(null, "", "/");
});

/** The parts of the match that the tutorial needs, without the map. */
function Match() {
  const panels = usePanels();
  const progress = useProgress("m");
  const [bridge] = [new EventBridge()];
  const parts = { store: store.store, bridge, panels };
  return (
    <div>
      <header>
        <EconomyPanel {...parts} />
        <MarketPanel {...parts} />
        <OrdersPanel {...parts} />
        <GuideButton progress={progress} />
      </header>
      <Guide match="m" store={store.store} progress={progress} />
    </div>
  );
}

let state: Changes;
let tick = 10;
const show = (changes: Changes = {}) => {
  state = { ...state, ...changes };
  tick += 5;
  act(() => store.set({ view: tutorialView({ ...state, tick }) }));
};
/** Long enough for the guide to look twice. */
const wait = () => act(() => vi.advanceTimersByTimeAsync(400));
async function begin(changes: Changes = {}) {
  state = changes;
  show();
  render(<Match />);
  await wait();
}

const guide = () => screen.getByRole("region", { name: /^Tutorial, step/ });
const title = () => within(guide()).getByRole("heading").textContent;
const target = () => document.querySelector<HTMLElement>("[data-guide-target]");
async function press(name: string) {
  fireEvent.click(within(guide()).getByRole("button", { name }));
  await wait();
}

/** Does what the guide says: uses the control in the frame, with what the guide names. */
async function follow(): Promise<void> {
  const control = target();
  const said = guide().querySelector(".next [role=status]")?.textContent ?? "";
  if (control instanceof HTMLSelectElement) {
    const option = [...control.options].find(({ text }) => text && said.includes(text));
    fireEvent.change(control, { target: { value: option?.value } });
  } else if (control instanceof HTMLInputElement && control.type !== "radio") {
    fireEvent.change(control, { target: { value: /Type (\d+)/.exec(said)?.[1] } });
  } else if (control) {
    fireEvent.click(control);
  }
  await wait();
}

/** Follows the guide until an order goes out, and answers it as the server does. */
async function order(result: Changes): Promise<Intention | undefined> {
  const before = store.sent.length;
  for (let i = 0; i < 12 && store.sent.length === before; i++) {
    await follow();
  }
  const sent = store.sent[before];
  await act(async () => store.answer({ status: "accepted", tick }));
  show(result);
  await wait();
  return sent;
}

test("a player who does only what the guide says gets to the end", async () => {
  await begin();
  expect(title()).toBe("Tutorial, step 1 of 9 Welcome");
  expect(guide().textContent).toContain("You lead Ming");
  expect(target()).toBeNull();
  await press("Go on");

  expect(title()).toContain("Feed your people");
  const farm = { queue: [{ id: 1, building: "grain_farm" }] };
  expect(await order({ provinces: [graz(), capital(farm)] })).toEqual({
    case: "queueBuilding",
    value: { province: "graz", building: "grain_farm", good: "grain" },
  });

  expect(title()).toContain("Buy on the world market");
  expect(guide().textContent).toContain(
    "The rules of the game value a unit of timber at 0.25 ducats. If you offer more,",
  );
  expect(guide().textContent).toContain("Done: the order is in the queue. It takes 20 min");
  expect(
    await order({ market: { ownOffers: [{ id: 1n, side: 1, good: "timber" }] } }),
  ).toMatchObject({
    case: "postOffer",
    value: { good: "timber", quantity: 10_000n, price: 1_000n },
  });

  expect(title()).toContain("Prepare your defence");
  const both = { queue: [...farm.queue, { id: 2, building: "sawmill" }] };
  expect(await order({ provinces: [graz(), capital(both)] })).toMatchObject({
    case: "queueBuilding",
    value: { building: "sawmill" },
  });

  expect(title()).toContain("Train soldiers");
  const all = { ...both, recruitment: [{ id: 3, unit: "archers" }] };
  expect(await order({ provinces: [graz(), capital(all)] })).toMatchObject({
    case: "recruitUnit",
    value: { unit: "archers" },
  });

  expect(title()).toContain("What an attack looks like");
  expect(target()).toBeNull();
  await press("Go on");

  expect(title()).toContain("Do not grow too fast");
  await follow();
  await follow();
  expect(target()?.textContent).toBe("79 of a capacity of 100");
  await press("Go on");

  expect(title()).toContain("Rule while you sleep");
  expect(await order({ reserves: [{ good: "grain", amount: 500_000n }] })).toEqual({
    case: "setReserve",
    value: { good: "grain", amount: 500_000n },
  });

  expect(title()).toBe("Tutorial, step 9 of 9 You are ready");
  expect(target()).toBeNull();
  await press("End it and create a match");
  expect(request).toHaveBeenCalledWith("DELETE", "/api/matches/m/seat");
  expect(window.location.pathname).toBe("/lobby/new");
});

test("orders count that were given before the guide asked for them, and while it was hidden", async () => {
  await begin({ reserves: [{ good: "", amount: 1n }] });
  await press("Hide the guide");
  expect(screen.queryByRole("region", { name: /^Tutorial/ })).toBeNull();
  const button = screen.getByRole("button", { name: "Guide" });
  expect(document.activeElement).toBe(button);
  expect(button.getAttribute("aria-expanded")).toBe("false");
  show({ market: { ownOffers: [{ id: 1n, good: "tea" }] } });
  show({ market: {} }); // It has traded.
  fireEvent.click(button);
  await press("Go on");
  expect(title()).toContain("Feed your people");
  await press("Skip this step");
  expect(title()).toContain("Prepare your defence");
  await press("Skip this step");
  await press("Skip this step");
  await press("Go on");
  await press("Go on");
  expect(title()).toContain("You are ready");
});

test("goes on where it was after a reload", async () => {
  await begin();
  await press("Go on");
  show({ provinces: [graz({ queue: [{ id: 1, building: "grain_farm" }] }), capital()] });
  await wait();
  expect(title()).toContain("Buy on the world market");
  cleanup();
  // The farm is ready, so the view no longer says that it was ordered.
  await begin();
  expect(title()).toContain("Buy on the world market");
  expect(guide().textContent).not.toContain("Done:");
});

test("does not steal the focus, and says only what is new", async () => {
  await begin();
  await press("Go on");
  // The player's own click moves it, because the button is gone.
  expect(document.activeElement).toBe(within(guide()).getByRole("heading"));
  const economy = screen.getByRole("button", { name: "Economy" });
  economy.focus();
  const said = within(guide()).getAllByRole("status");
  const changes = vi.fn();
  const observer = new MutationObserver(changes);
  for (const one of said) {
    observer.observe(one, { childList: true, subtree: true, characterData: true });
  }
  for (let i = 0; i < 5; i++) {
    show({ economy: { finances: { money: BigInt(i) } } });
    await wait();
  }
  expect(changes).not.toHaveBeenCalled();
  observer.disconnect();
  expect(document.activeElement).toBe(economy);
});

test("takes the player to the control, through the panel and the page", async () => {
  await begin();
  await press("Go on");
  await press("Take me there");
  await wait();
  await wait();
  expect(screen.getByRole("region", { name: "Economy" })).toBeTruthy();
  expect(target()?.dataset.guide).toBe("building");
  expect(document.activeElement).toBe(target());
});

test.each(TEST_LANGUAGES)(
  "finds the panel, the page and the control in %s",
  async (_, messages) => {
    await loadMessages(messages);
    await begin();
    const click = async (text: string) => {
      const buttons = [...document.querySelectorAll<HTMLElement>(".guide button")];
      fireEvent.click(buttons.find((one) => one.textContent === text) as HTMLElement);
      await wait();
    };
    await click(t("tutorial.goOn"));
    expect(target()?.dataset.guide).toBe("panel economy");
    // It calls the button by the text that stands on it.
    const said = () => document.querySelector(".guide .next [role=status]")?.textContent;
    expect(said()).toBe(t("tutorial.openAtTheTop", { name: target()?.textContent ?? "" }));
    fireEvent.click(target() as HTMLElement);
    await wait();
    expect(target()?.dataset.guide).toBe("page provinces");
    expect(said()).toBe(t("tutorial.goToThePage", { name: target()?.textContent ?? "" }));
    await click(t("tutorial.takeMeThere"));
    await wait();
    expect(target()?.dataset.guide).toBe("building");
    expect(document.activeElement).toBe(target());
  },
);

test("finds another way when what it points at is lost, and says so when there is none", async () => {
  await begin({ provinces: [graz({ freeSlots: 0 }), capital()] });
  await press("Go on");
  await follow();
  await follow();
  expect(guide().textContent).toContain("Choose Vienna in the list");
  show({ provinces: [graz()] });
  await wait();
  expect(guide().textContent).toContain("Choose “Grain farm”");
  show({ provinces: [graz({ freeSlots: 0 })] });
  await wait();
  expect(guide().textContent).toContain("No province of yours has a free place");
  expect(target()).toBeNull();
  await press("Skip this step");
  expect(title()).toContain("Buy on the world market");
});

test("an order that the server refuses leaves the step open", async () => {
  await begin();
  await press("Go on");
  while (store.sent.length === 0) {
    await follow();
  }
  await act(async () => store.answer({ status: "rejected", code: 0 } as never));
  show();
  await wait();
  expect(title()).toContain("Feed your people");
});

test("shows nothing before the first view", () => {
  render(<Match />);
  expect(screen.queryByRole("region")).toBeNull();
});

test("says so when the tutorial cannot be ended, and takes one that is over for ended", async () => {
  await begin();
  for (const name of ["Go on", ...Array<string>(4).fill("Skip this step"), "Go on", "Go on"]) {
    await press(name);
  }
  await press("Skip this step");
  ending = new ApiError("internal");
  await press("End the tutorial");
  expect(within(guide()).getByRole("alert").textContent).toMatch("did not work");
  ending = new ApiError("match_closed");
  await press("End the tutorial");
  expect(window.location.pathname).toBe("/");
});
