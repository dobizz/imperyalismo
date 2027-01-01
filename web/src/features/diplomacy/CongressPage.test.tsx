import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "../../game/bridge";
import { request } from "../../net/api";
import { ResolutionKind, ResolutionVerdict } from "../../net/gen/imperyalismo/v1/congress_pb";
import { CommandResultCode } from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome } from "../../net/matchStore";
import type { SentCatalogue } from "../economy/catalogue";
import { FakeStore } from "../economy/testEconomy";
import { usePanels } from "../panel/usePanels";
import { newConferenceData } from "./catalogue";
import { costOf } from "./conference";
import { DiplomacyPanel } from "./DiplomacyPanel";
import {
  diplomaticView,
  type Sent,
  sentConference,
  sentCongress,
  sentDiplomacy,
} from "./testDiplomacy";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

const { EMBARGO, CLAIM, CONDEMNATION } = ResolutionKind;
const nations = ["Japan", "Mali", "Ming"].map((name) => ({ key: name.toLowerCase(), name }));
const catalogue: SentCatalogue = { ...sentDiplomacy, congress: sentCongress };
let fake: FakeStore;
const serve = (sent: SentCatalogue) =>
  vi
    .mocked(request)
    .mockImplementation(async (_, path) => (path === "/api/nations" ? { nations } : sent));

beforeEach(() => {
  serve(catalogue);
  fake = new FakeStore();
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const Screen = () => (
  <DiplomacyPanel store={fake.store} bridge={new EventBridge()} panels={usePanels()} />
);
const button = (name: string | RegExp) => screen.getByRole("button", { name });
const click = async (name: string | RegExp) =>
  act(async () => {
    button(name).focus();
    fireEvent.click(button(name));
  });
const answer = (outcome?: CommandOutcome) => act(async () => fake.answer(outcome));
const text = (name: string) => screen.getByRole("region", { name }).textContent;
const refuse = (code: CommandResultCode) => answer({ status: "rejected", code, tick: 1 });

type SentCongressView = NonNullable<Sent["congress"]>;
const delegates = [
  { nation: "japan", votes: 72 },
  { nation: "mali", votes: 50, wins: 2 },
  { nation: "ming", votes: 70, wins: 1 },
];
/** The first Congress of a match of a week, before the vote. */
const early = { session: 1, voteTick: 3_000, decideTick: 9_000, delegates };
const see = (congress: SentCongressView = {}) =>
  diplomaticView({ congress: { ...early, ...congress } });
const show = (congress: SentCongressView) => act(async () => fake.set({ view: see(congress) }));

async function open(congress?: SentCongressView) {
  fake.set({ view: see(congress) });
  render(<Screen />, { wrapper: StrictMode });
  await click("Diplomacy");
  await click("Congress");
}

test("says when nations can propose and who has how many votes", async () => {
  await open();
  expect(text("Congress")).toMatch("propose resolutions for another 9 min");
  expect(text("Congress")).toMatch("every 25 years of the game");
  expect(text("Congress")).toMatch("at least 10");
  expect(text("Votes of the nations")).toBe(
    "Votes of the nationsJapan: 72 votesYou: 70 votes, 1 resolution wonMali: 50 votes, 2 resolutions won",
  );
  expect(text("Resolutions")).toMatch("Nobody has proposed anything yet.");
  await show({ voteTick: 0, decideTick: 600 });
  await act(async () =>
    fake.set({ view: { ...see({ voteTick: 0, decideTick: 600 }), tick: 300 } }),
  );
  expect(text("Congress")).toMatch("nothing to vote on this time");
  expect(screen.queryByRole("region", { name: "Resolutions" })).toBeNull();
  await show({ session: 0 });
  expect(text("Congress")).toMatch("No other Congress follows");
  await show({ delegates: [{ nation: "japan", votes: 1 }] });
  expect(document.body.textContent).not.toMatch("would come to a vote now");
  expect(text("Congress")).toMatch("There is no vote with fewer than 3 nations of players.");
  expect(text("Congress")).toMatch("Your nation has no vote.");
  expect(screen.queryByRole("form", { name: "Your resolution" })).toBeNull();
  await act(async () => fake.set({ view: diplomaticView() }));
  expect(screen.getByText("This match has no Congress.")).toBeTruthy();
});

test("proposes an embargo, a claim or a condemnation, and withdraws it", async () => {
  await open({ claims: [{ province: "gao", nation: "mali" }] });
  const choose = (label: string, value: string) =>
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
  await click("Propose it"); // Nothing is chosen.
  expect(fake.sent).toEqual([]);
  expect(screen.getByRole("form", { name: "Your resolution" }).textContent).toMatch(
    "no nation of a player trades with them",
  );
  choose("Which nation", "mali");
  await click("Propose it");
  await click("Propose it");
  expect(fake.sent).toEqual([
    { case: "proposeResolution", value: { kind: EMBARGO, nation: "mali", province: "" } },
  ]);
  expect(text("Resolutions")).toMatch("Sent…");
  await answer();
  expect((screen.getByLabelText("Which nation") as HTMLSelectElement).value).toBe("");

  fireEvent.click(screen.getByLabelText("A claim to a province"));
  expect(text("Resolutions")).toMatch("costs the claimant only 25% of its points");
  expect(text("Resolutions")).toMatch("So all learn who holds that province.");
  choose("Which province", "gao");
  await click("Propose it");
  expect(fake.sent[1]).toEqual({
    case: "proposeResolution",
    value: { kind: CLAIM, nation: "", province: "gao" },
  });
  await refuse(CommandResultCode.INVALID_TARGET);
  expect(screen.getByRole("alert").textContent).toMatch("no claim to that province any more");
  await show({ claims: [] });
  expect(text("Resolutions")).toMatch("You have no claim.");

  fireEvent.click(screen.getByLabelText("A condemnation of a nation"));
  expect(text("Resolutions")).toMatch("They lose reputation (−20)");
  await show({
    proposals: [
      { kind: CONDEMNATION, proposer: "japan", nation: "ming" },
      { kind: CLAIM, proposer: "ming", nation: "mali", province: "gao" },
    ],
  });
  const list = screen.getAllByRole("listitem").map((item) => item.textContent);
  expect(list[0]).toBe(
    "A condemnation of you, proposed by Japan. This one would come to a vote now.",
  );
  expect(list[1]).toMatch("Your claim to gao, against Mali, proposed by you.");
  await click("Withdraw your resolution");
  await click("Withdraw your resolution");
  expect(fake.sent.slice(2)).toEqual([{ case: "withdrawResolution", value: {} }]);
  await refuse(CommandResultCode.NOT_ABLE);
  expect(screen.getByRole("alert").textContent).toMatch("The vote has begun.");
});

const motion = { kind: EMBARGO, proposer: "japan", nation: "mali" };

test("votes, and says what silence means", async () => {
  await open({ motion, mayVote: true, silentFavour: true });
  expect(text("Congress")).toMatch("The result follows in 29 min.");
  expect(text("The vote")).toMatch("An embargo on Mali, proposed by Japan.");
  expect(text("The vote")).toMatch(
    "If you stay silent, your nation votes for it, because its relation with Japan is better than that with Mali.",
  );
  expect(screen.queryByRole("region", { name: "Resolutions" })).toBeNull();
  await click("Vote against it");
  await click("Vote for it"); // Not before the answer.
  expect(fake.sent).toEqual([{ case: "castVote", value: { session: 1, favour: false } }]);
  expect(text("The vote")).toMatch("Sent…");
  await answer();
  await show({ motion, mayVote: true, favour: false });
  expect(text("The vote")).toMatch("You have voted against it.");
  expect(button("Vote against it").getAttribute("aria-pressed")).toBe("true");
  await click("Vote against it");
  expect(fake.sent).toHaveLength(1);
  await click("Vote for it");
  expect(fake.sent[1]).toEqual({ case: "castVote", value: { session: 1, favour: true } });
  await refuse(CommandResultCode.NOT_ABLE);
  expect(screen.getByRole("alert").textContent).toMatch("Your vote did not count.");
  await show({ motion, mayVote: true, favour: true });
  expect(text("The vote")).toMatch("You have voted for it.");
  await show({ motion, mayVote: true });
  expect(text("The vote")).toMatch(
    "votes against it, because its relation with Japan is no better",
  );
});

test("the two sides of a resolution have no choice", async () => {
  await open({ motion: { ...motion, nation: "ming" } });
  expect(text("The vote")).toMatch("An embargo on you, proposed by Japan.");
  expect(text("The vote")).toMatch("You vote against it, because it is about you.");
  expect(text("The vote")).toMatch("no nation of a player trades with you.");
  expect(screen.queryByRole("button", { name: "Vote for it" })).toBeNull();
  await show({ motion: { ...motion, proposer: "ming" } });
  expect(text("The vote")).toMatch("You vote for it, because you proposed it.");
});

test("shows who voted how, and what is in force", async () => {
  const votes = [
    { nation: "japan", votes: 72, favour: true },
    { nation: "mali", votes: 50, favour: false },
    { nation: "ming", votes: 70, favour: true },
  ];
  const { ADOPTED, REJECTED, LAPSED } = ResolutionVerdict;
  await open({
    last: { resolution: motion, verdict: ADOPTED, votes },
    inForce: motion,
    untilTick: 6_000,
  });
  expect(text("The last vote")).toBe(
    "The last voteAn embargo on Mali was adopted.For: 142 votesJapan: 72You: 70Against: 50 votesMali: 50",
  );
  expect(text("In force")).toMatch("An embargo on Mali, for another 19 min.");
  await show({ last: { resolution: motion, verdict: REJECTED, votes: [] } });
  expect(text("The last vote")).toMatch("An embargo on Mali was rejected.");
  expect(screen.queryByRole("region", { name: "In force" })).toBeNull();
  await show({ last: { resolution: { ...motion, kind: 9 as ResolutionKind }, verdict: LAPSED } });
  expect(text("The last vote")).toMatch("does not know came to no result");
});

test("shows a Congress before its numbers have loaded", async () => {
  serve(sentDiplomacy);
  await open({ inForce: { kind: CLAIM, proposer: "japan", nation: "ming", province: "gao" } });
  expect(text("In force")).toMatch("The claim of Japan to gao, against you");
  expect(text("In force")).toMatch("fewer points in a peace conference");
  expect(text("Congress")).not.toMatch("at least");
  fireEvent.click(screen.getByLabelText("A condemnation of a nation"));
  expect(text("Resolutions")).toMatch("They lose reputation, and with it votes, once.");
});

test("a recognised claim makes a province cheap in a conference", () => {
  const data = newConferenceData({ conference: sentConference });
  const cost = (proposer: string, province: string, kind = CLAIM, percent = 25) => {
    const view = see({ inForce: { kind, proposer, nation: "mali", province } });
    const rules = { congress: { ...sentCongress, claim_percent: percent } };
    return costOf("gao", undefined, data, {
      ...{ own: "ming", occupations: view.occupations, congress: view.congress },
      catalogue: rules as unknown as Parameters<typeof costOf>[3]["catalogue"],
    });
  };
  expect(cost("ming", "gao")).toBe(5);
  expect(cost("ming", "gao", CLAIM, 90)).toBe(10); // Never dearer than what the nation holds.
  expect(cost("japan", "gao")).toBe(20);
  expect(cost("ming", "niani")).toBe(20);
  expect(cost("ming", "gao", EMBARGO)).toBe(20);
});

// The server answers an order before it sends the view with its effect.
test("the first resolution is not missing before the view has it", async () => {
  await open();
  fireEvent.change(screen.getByLabelText("Which nation"), { target: { value: "mali" } });
  await click("Propose it");
  const none = "Nobody has proposed anything yet.";
  expect(text("Resolutions")).not.toMatch(none);
  await answer({ status: "accepted", tick: 301 });
  expect(text("Resolutions")).not.toMatch(none);
  expect(text("Resolutions")).toMatch("Sent…");
  const proposals = [{ kind: EMBARGO, proposer: "ming", nation: "mali" }];
  await act(async () => fake.set({ view: { ...see({ proposals }), tick: 301 } }));
  expect(text("Resolutions")).not.toMatch("Sent…");
  await click("Withdraw your resolution");
  await answer({ status: "accepted", tick: 302 });
  await click("Withdraw your resolution");
  expect(fake.sent).toHaveLength(2);
  await act(async () => fake.set({ view: { ...see(), tick: 302 } }));
  expect(text("Resolutions")).toMatch(none);
});

test("a vote cannot be sent again before the view has it", async () => {
  await open({ motion, mayVote: true });
  await click("Vote for it");
  await answer({ status: "accepted", tick: 301 });
  await click("Vote for it");
  await click("Vote against it");
  expect(fake.sent).toHaveLength(1);
  expect(text("The vote")).toMatch("Sent…");
});
