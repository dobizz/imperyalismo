import { expect, test } from "vitest";
import { CommandResultCode } from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome, Intention } from "../../net/matchStore";
import { describeLostOffer, describeMarketProblem } from "./words";

const post: Intention = { case: "postOffer", value: {} };
const cancel: Intention = { case: "cancelOffer", value: {} };
const refused = (code: number): CommandOutcome => ({ status: "rejected", code, tick: 1 });

test("every refusal has plain words, also one that a newer server sends", () => {
  const { NOT_ABLE, INVALID_TARGET, MALFORMED } = CommandResultCode;
  expect(describeMarketProblem(post, refused(NOT_ABLE))).toMatch("lacks the goods or the money");
  expect(describeMarketProblem(post, refused(INVALID_TARGET))).toMatch("not a partner");
  expect(describeMarketProblem(post, refused(MALFORMED))).toMatch("too large");
  expect(describeMarketProblem(cancel, refused(INVALID_TARGET))).toMatch("gone already");
  for (const intention of [post, cancel, { case: undefined }]) {
    for (const code of [0, 2, 3, 4, 5, 99]) {
      expect(describeMarketProblem(intention, refused(code))).toMatch(/^[A-Z].*\.$/);
    }
  }
  expect(describeMarketProblem(post, { status: "unanswered" })).toMatch("connection ended");
  expect(describeMarketProblem(post, { status: "accepted", tick: 1 })).toBe("");
});

test("a change that failed halfway says that the old offer is gone", () => {
  expect(describeLostOffer(post, { status: "accepted", tick: 1 })).toBe("");
  const text = describeLostOffer(post, refused(CommandResultCode.NOT_ABLE));
  expect(text).toMatch(/^Your old offer is gone/);
  expect(text).toMatch("lacks the goods");
  expect(text).toMatch("still in the form");
});
