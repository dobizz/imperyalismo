import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { expect, test } from "vitest";
import { EliminationRoute, GameOverSchema } from "../../net/gen/imperyalismo/v1/server_pb";
import { match, seat } from "../lobby/testMatch";
import { outcomeOf } from "./outcome";

const said = (over: MessageInitShape<typeof GameOverSchema>) => create(GameOverSchema, over);
const you = { you: true, nation: "ming" };
const mali = seat(2, { nation: "mali" });
const running = match({ status: "running", seats: [seat(1, you), mali] });

test("a match that goes on has no outcome", () => {
  expect(outcomeOf(undefined, null, false)).toBeUndefined();
  expect(outcomeOf(running, null, false)).toBeUndefined();
  expect(outcomeOf(running, null, true)?.kind).toBe("unknown");
});

test("takes what the socket says before the lobby knows it", () => {
  for (const [route, words] of [
    [EliminationRoute.MILITARY, "military"],
    [EliminationRoute.ECONOMIC, "economic"],
    [EliminationRoute.DIPLOMATIC, "diplomatic"],
    [EliminationRoute.RESIGNED, "resigned"],
    [9 as EliminationRoute, undefined],
  ] as const) {
    expect(outcomeOf(running, said({ route }), true)).toEqual({
      ...{ kind: "lost", route: words, finished: false, winner: "", timeUp: false },
    });
  }
  const won = said({ matchOver: true, won: true, winner: "ming" });
  expect(outcomeOf(running, won, true)).toEqual({
    kind: "won",
    finished: true,
    winner: "ming",
    timeUp: false,
  });
  expect(outcomeOf(undefined, said({ matchOver: true }), true)?.kind).toBe("over");
});

test("takes what the lobby says when the match is opened again", () => {
  const lost = seat(1, { ...you, eliminated: true, elimination: "economic" });
  expect(outcomeOf({ ...running, seats: [lost, mali] }, null, false)).toEqual({
    ...{ kind: "lost", route: "economic", finished: false, winner: "", timeUp: false },
  });
  const finished = { ...running, status: "finished" } as const;
  expect(outcomeOf({ ...finished, seats: [lost, mali], winner: 2 }, null, false)).toEqual({
    ...{ kind: "lost", route: "economic", finished: true, winner: "mali", timeUp: false },
  });
  expect(outcomeOf({ ...finished, winner: 1 }, null, false)?.kind).toBe("won");
  expect(outcomeOf(finished, null, false)).toEqual({
    kind: "over",
    finished: true,
    winner: "",
    timeUp: false,
  });
});

test("knows from both that the time was up", () => {
  expect(outcomeOf(running, said({ matchOver: true, timeUp: true }), true)?.timeUp).toBe(true);
  const finished = { ...running, status: "finished" } as const;
  expect(outcomeOf({ ...finished, ended_by: "time" }, null, false)?.timeUp).toBe(true);
  expect(outcomeOf({ ...finished, ended_by: "last_nation" }, null, false)?.timeUp).toBe(false);
});
