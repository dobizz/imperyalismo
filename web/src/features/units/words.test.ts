import { expect, test } from "vitest";
import { CommandResultCode } from "../../net/gen/imperyalismo/v1/server_pb";
import { describeRefusal } from "./words";

test("says why an order did not work", () => {
  expect(describeRefusal({ status: "accepted", tick: 1 })).toBe("");
  expect(describeRefusal({ status: "unanswered" })).toMatch("connection");
  expect(describeRefusal({ status: "not-sent", reason: "closed" })).toMatch("could not be sent");
  for (const [code, words] of [
    [CommandResultCode.INVALID_TARGET, "no longer"],
    [CommandResultCode.NOT_ABLE, "ever get there"],
    [CommandResultCode.RATE_LIMITED, "too fast"],
    [CommandResultCode.MALFORMED, "refused"],
  ] as const) {
    expect(describeRefusal({ status: "rejected", code, tick: 1 })).toMatch(words);
  }
});
