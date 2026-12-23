import { expect, test } from "vitest";
import { leave } from "./leave";

test("goes to the address", () => {
  leave("#gone");
  expect(window.location.hash).toBe("#gone");
});
