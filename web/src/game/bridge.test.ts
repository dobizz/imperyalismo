import { expect, expectTypeOf, test, vi } from "vitest";
import { EventBridge, type GameEvents } from "./bridge";

test("delivers events with their data, in both directions", () => {
  const bridge = new EventBridge();
  const { signal } = new AbortController();
  const onReady = vi.fn();
  const onInput = vi.fn();
  bridge.on("ready", onReady, signal);
  bridge.on("inputEnabled", onInput, signal);

  bridge.emit("inputEnabled", false);
  expect(onInput.mock.calls).toEqual([[false]]);
  expect(onReady).not.toHaveBeenCalled();

  bridge.emit("ready");
  expect(onReady).toHaveBeenCalledOnce();
});

test("ignores events that nobody listens to", () => {
  expect(() => new EventBridge().emit("ready")).not.toThrow();
});

test("stops only the listener whose signal aborts", () => {
  const bridge = new EventBridge();
  const first = new AbortController();
  const second = new AbortController();
  const listener = vi.fn();
  bridge.on("ready", listener, first.signal);
  bridge.on("ready", listener, second.signal);

  first.abort();
  bridge.emit("ready");
  expect(listener).toHaveBeenCalledOnce();

  second.abort();
  bridge.emit("ready");
  expect(listener).toHaveBeenCalledOnce();
});

test("does not call a listener that an earlier one removed", () => {
  const bridge = new EventBridge();
  const controller = new AbortController();
  const later = vi.fn();
  bridge.on("ready", () => controller.abort(), new AbortController().signal);
  bridge.on("ready", later, controller.signal);
  bridge.emit("ready");
  expect(later).not.toHaveBeenCalled();
});

test("never adds a listener whose signal has already aborted", () => {
  const bridge = new EventBridge();
  const listener = vi.fn();
  bridge.on("ready", listener, AbortSignal.abort());
  bridge.emit("ready");
  expect(listener).not.toHaveBeenCalled();
});

test("checks names and data at compile time", () => {
  const bridge = new EventBridge();
  expectTypeOf(bridge.emit<"ready">).parameters.toEqualTypeOf<["ready"]>();
  expectTypeOf(bridge.emit<"inputEnabled">).parameters.toEqualTypeOf<["inputEnabled", boolean]>();
  expectTypeOf<Parameters<typeof bridge.on>[0]>().toEqualTypeOf<keyof GameEvents>();
});
