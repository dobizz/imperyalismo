import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { StrictMode, useState } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "../../game/bridge";
import { request } from "../../net/api";
import { EncyclopediaOverMatch } from "./EncyclopediaOverMatch";
import { mark } from "./names";
import { answerWith } from "./testEncyclopedia";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

let bridge: EventBridge;
/** Whether the map takes input. */
let input: boolean;

beforeEach(() => {
  vi.mocked(request).mockImplementation(async (_, path) => answerWith(path));
  bridge = new EventBridge();
  input = true;
  bridge.on(
    "inputEnabled",
    (on) => {
      input = on;
    },
    new AbortController().signal,
  );
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const escaped = vi.fn();

/** A panel over a map, with something that the player typed. */
function Panel() {
  const [shown, setShown] = useState(true);
  return (
    // biome-ignore lint/a11y/noStaticElementInteractions: it only listens to what reaches it.
    <section className="panel" onKeyDown={escaped}>
      <h2 tabIndex={-1}>Stock</h2>
      <input aria-label="Price" />
      {shown && <p>You have 5 {mark("good", "timber", "timber")}.</p>}
      <button type="button" onClick={() => setShown(false)}>
        Sell all
      </button>
    </section>
  );
}

const open = () =>
  render(
    <EncyclopediaOverMatch bridge={bridge}>
      <Panel />
    </EncyclopediaOverMatch>,
    { wrapper: StrictMode },
  );
const dialog = () => screen.queryByRole("dialog", { name: "Encyclopedia" });
const follow = (name: string) =>
  act(async () => fireEvent.click(screen.getAllByRole("link", { name }).at(-1) as HTMLElement));
const press = (name: string) =>
  act(async () => fireEvent.click(screen.getByRole("button", { name })));
const heading = () => dialog()?.querySelector("h2")?.textContent;

test("a name opens its page over the match, and closing it leaves all as it was", async () => {
  open();
  expect(request).not.toHaveBeenCalled(); // Only who opens a page needs what is on it.
  const address = window.location.href;
  const price = screen.getByRole<HTMLInputElement>("textbox", { name: "Price" });
  fireEvent.change(price, { target: { value: "12" } });
  await follow("timber");
  expect(heading()).toBe("Timber");
  expect(document.activeElement?.textContent).toBe("Timber");
  expect(input).toBe(false);
  expect(window.location.href).toBe(address);

  await follow("lumber");
  expect(heading()).toBe("Lumber");
  await press("All pages and search");
  expect(heading()).toBe("Encyclopedia");
  await press("Back");
  await press("Back");
  expect(heading()).toBe("Timber");
  expect(screen.queryByRole("button", { name: "Back" })).toBeNull();
  await press("Close");
  expect(dialog()).toBeNull();
  expect(input).toBe(true);
  expect(price.value).toBe("12");
  expect(price.isConnected).toBe(true);
  expect(document.activeElement).toBe(screen.getByRole("link", { name: "timber" }));

  // What has loaded is kept.
  const calls = vi.mocked(request).mock.calls.length;
  await follow("timber");
  expect(heading()).toBe("Timber");
  expect(vi.mocked(request).mock.calls).toHaveLength(calls);
});

test("Escape closes the page alone, and the map stays off for the panel below", async () => {
  open();
  act(() => bridge.emit("inputEnabled", false)); // The panel has it.
  await follow("timber");
  const outside = vi.fn();
  window.addEventListener("keydown", outside);
  fireEvent.keyDown(document.activeElement as Element, { key: "Escape" });
  window.removeEventListener("keydown", outside);
  expect(outside).not.toHaveBeenCalled();
  expect(escaped).not.toHaveBeenCalled();
  expect(dialog()).toBeNull();
  expect(input).toBe(false);
});

test("the focus goes round in the dialog, and to the panel if the link has gone", async () => {
  open();
  await follow("timber");
  const tab = (shiftKey = false) => {
    fireEvent.keyDown(document.activeElement as Element, { key: "Tab", shiftKey });
    return document.activeElement?.textContent;
  };
  const all = dialog()?.querySelectorAll("a, button") as NodeListOf<HTMLElement>;
  expect(tab(true)).toBe("Close"); // The heading is after the buttons.
  expect(tab(true)).toBe("All pages and search");
  expect(tab(true)).toBe([...all].at(-1)?.textContent);
  expect(tab()).toBe("All pages and search");
  act(() => dialog()?.querySelector("h2")?.focus());
  expect(tab()).toBe(all[2]?.textContent);
  act(() => dialog()?.focus());
  expect(tab()).toBe("All pages and search");
  fireEvent.keyDown(document.activeElement as Element, { key: "a" });

  await press("Sell all"); // The match goes on, and the link below goes.
  await press("Close");
  expect(document.activeElement?.textContent).toBe("Stock");
});
