import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import type { EndReason, MatchState, MatchStore } from "../../net/matchStore";
import { ConnectionStatus } from "./ConnectionStatus";

afterEach(cleanup);

/** A store whose state the test sets. */
function fakeStore() {
  let state = { connection: { phase: "connecting" }, view: null } as MatchState;
  const listeners = new Set<() => void>();
  const reconnect = vi.fn();
  const store = {
    subscribe: (listener: () => void) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    getState: () => state,
    reconnect,
  } as unknown as MatchStore;
  const set = (connection: MatchState["connection"], tick?: number) =>
    act(() => {
      state = { ...state, connection, view: tick === undefined ? null : ({ tick } as never) };
      for (const changed of listeners) changed();
    });
  return { store, set, reconnect };
}

const said = () => screen.getByRole("status").textContent;

test("says how the connection is, and the tick", () => {
  const { store, set } = fakeStore();
  render(<ConnectionStatus store={store} />);
  expect(said()).toBe("Connecting…");
  set({ phase: "live" }, 42);
  expect(said()).toBe("Live");
  expect(screen.getByText("Tick 42")).toBeTruthy();
  set({ phase: "reconnecting" }, 42);
  expect(said()).toBe("Connection lost. Reconnecting…");
  expect(screen.getByText("Last seen at tick 42")).toBeTruthy();
  set({ phase: "idle" });
  expect(said()).toBe("");
  expect(screen.queryByText(/tick/i)).toBeNull();
});

test.each<[EndReason, RegExp]>([
  ["signed-out", /no longer signed in/],
  ["no-seat", /no seat/],
  ["over", /over for you/],
  ["not-running", /no longer running/],
  ["paused", /is paused/],
  ["suspended", /is suspended, because the game was updated.*waits for the operator/],
  ["refused", /does not accept/],
  ["seat-taken", /bot plays your seat/],
  ["replaced", /opened somewhere else/],
  ["outdated", /has been updated/],
  ["fault", /fault in the game/],
])("says why the connection ended: %s", (reason, text) => {
  const { store, set, reconnect } = fakeStore();
  render(<ConnectionStatus store={store} />);
  set({ phase: "ended", reason });
  expect(said()).toMatch(text);
  const button = screen.queryByRole("button", { name: "Play here" });
  expect(button !== null).toBe(reason === "replaced");
  if (button) {
    fireEvent.click(button);
    expect(reconnect).toHaveBeenCalled();
  }
});
