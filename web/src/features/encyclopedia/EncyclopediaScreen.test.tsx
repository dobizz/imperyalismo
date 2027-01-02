import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { usePath } from "../../app/usePath";
import { ApiError, request } from "../../net/api";
import { EncyclopediaScreen } from "./EncyclopediaScreen";
import { answerWith, sentCatalogue, sentEncyclopedia } from "./testEncyclopedia";
import { describeResults, describeStart, describeTimes } from "./words";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

beforeEach(() => {
  vi.mocked(request).mockImplementation(async (_, path) => answerWith(path));
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  window.history.replaceState(null, "", "/");
});

const Screen = () => <EncyclopediaScreen path={usePath()} />;

async function open(page = "") {
  window.history.replaceState(null, "", `/encyclopedia${page}`);
  render(<Screen />, { wrapper: StrictMode });
  await act(async () => {});
}

const article = () => screen.getByRole("article");
const heading = () => screen.getByRole("heading", { level: 2 });
const section = (name: string | RegExp) => screen.getByRole("region", { name }).textContent;
const fact = (term: string) => screen.getByText(term).nextElementSibling?.textContent;
const follow = (name: string) =>
  act(async () => fireEvent.click(screen.getAllByRole("link", { name })[0] as HTMLElement));

test("every page renders, has the focus on its heading and shows its sources", async () => {
  const { goods, nations, techs, events, topics } = sentEncyclopedia;
  const pages = [
    ...sentCatalogue.goods.map(({ key, name }) => [`/good/${key}`, name]),
    ...nations.map(({ key, name }) => [`/nation/${key}`, name]),
    ...(sentCatalogue.techs ?? []).map(({ key, name }) => [`/technology/${key}`, name]),
    ...(sentCatalogue.events ?? []).map(({ key, name }) => [`/event/${key}`, name]),
    ...topics.map(({ key, name }) => [`/topic/${key}`, name]),
  ];
  expect(pages).toHaveLength(
    [goods, nations, techs, events, topics].reduce((sum, list) => sum + list.length, 0),
  );
  for (const [page, name] of pages) {
    await open(page);
    expect(heading().textContent).toBe(name);
    expect(document.activeElement).toBe(heading());
    expect(
      article().querySelector(".sources") ?? screen.queryByText("The game data gives none."),
    ).not.toBeNull();
    cleanup();
  }
});

test("a good says what makes it, what uses it and where it can lie", async () => {
  await open("/good/timber");
  expect(fact("Kind")).toBe("Raw material");
  expect(fact("Deposit")).toBe("None needed");
  expect(article().textContent).toMatch("Every nation can extract it from the start.");
  expect(section("What uses it")).toMatch(
    "SawmillAt most 1 lumber a minute from 2 timber and 1 labour.Building: Sawmill (10).",
  );
  await follow("lumber");
  expect(window.location.pathname).toBe("/encyclopedia/good/lumber");
  expect(section("What makes it")).toMatch("Sawmill");
  expect(section("What uses it")).toMatch("Nothing. It can be traded.");
  expect(section("Technologies")).toBe("TechnologiesWater saw: Output of lumber +10%.");
  expect(section("Sources")).toBe("SourcesThe game data gives none.");
  cleanup();

  await open("/good/tea");
  expect(section("What uses it")).toMatch("Artisans and masters consume it as a luxury.");
  expect(section("Where it can lie, with sources")).toMatch(
    /Wuyi hillsA book of teaA coastToo early\.B$/,
  );
  expect(section("Where the game differs from history")).toMatch("The game knows one tea.");
  // The sources are those of the regions.
  expect(screen.queryByRole("region", { name: "Sources" })).toBeNull();
  cleanup();

  await open("/good/arms");
  expect(section("What uses it")).toMatch(
    "Recruiting, before technologies change it: Pikemen (1).Supplies of a unit each minute: Pikemen (0.05).",
  );
  cleanup();
  await open("/good/paper");
  expect(section("What uses it")).toMatch("Research uses it up.Training an artisan (1).");
  cleanup();
  await open("/good/silver");
  expect(section("What uses it")).toMatch("It becomes money: 8 ducats for each unit.");
  expect(fact("Deposit")).toMatch("a survey has to find");
  cleanup();
  // A newer server may know more than this client.
  await open("/good/curio");
  expect([fact("Kind"), fact("Deposit")]).toEqual(["Good", "Only from a deposit"]);
});

test("a staple food is one of several", () => {
  expect(describeStart("staple", "raw")).toBe("Every nation can extract it from the start.");
  expect(describeStart("staple", "food")).toMatch("it, or another food,");
});

test("a nation says how it starts, and links to what it knows", async () => {
  await open("/nation/mali");
  expect(fact("Rulers in 1500")).toBe("Mahmud, Mansa, from about 1481Another, Regent, from 1490");
  expect(fact("Main culture")).toBe("Upper Mande");
  expect(fact("Capital at the start")).toBe("Tombouctou (Timbuktu)");
  expect(fact("Provinces at the start")).toBe("Tombouctou (Timbuktu) and Djenné");
  expect(fact("Head start")).toMatch("Fine saw");
  expect(fact("Also knows at the start")).toBe("Tales");
  expect(section("Leaning around 1500: Learning")).toMatch(/The ruler paid scholars\..*Letters$/);
  expect(section("Where the game differs from history")).toMatch("Its lands were wider.");
  expect(section("Historical events that can concern it")).toMatch("The great fair of Potosí");
  // The bracket that closes the sentence is no part of the address.
  const source = within(screen.getByRole("region", { name: "Sources" })).getByRole("link");
  expect(source.getAttribute("href")).toBe("https://example.org/Mali_(empire)");
  expect(source.getAttribute("rel")).toBe("noopener noreferrer");
  expect(section("Sources")).toBe("SourcesA chronicle (https://example.org/Mali_(empire)).");
  await follow("Tales");
  expect(heading().textContent).toBe("Tales");
  expect(fact("Known at the start by")).toBe("Manden Kurufaba (Mali)");
  cleanup();

  await open("/nation/viet");
  expect(article().textContent).toMatch("A minor nation, which no player leads.");
  expect(fact("Ruler in 1500")).toBe("Lê Hiến Tông, Emperor, from 1497");
  expect(screen.queryByText("Head start")).toBeNull();
});

test("a technology says what it needs and does, and who starts with it", async () => {
  await open("/technology/fine_saw");
  expect(fact("Branch")).toBe("Industry");
  expect(fact("Not before")).toBe("about 1445");
  expect(fact("Needs")).toBe("Water saw");
  expect(fact("Leads to")).toBe("Steam saw");
  expect(fact("Known at the start by")).toBe("Manden Kurufaba (Mali) alone");
  expect(section("What it does")).toMatch("It changes no numbers.");
  await follow("Water saw");
  expect([fact("Not before"), fact("Needs")]).toEqual(["300 BC", "Nothing"]);
  expect(fact("Known at the start by")).toBe("Every nation");
  await follow("Fine saw");
  await follow("Steam saw");
  expect(fact("Known at the start by")).toBe("Nobody");
  expect(section("What it does")).toMatch("Lets you recruit pikemen.");
  expect(section("Where the game differs from history")).toMatch("Others had it too.");
});

test("an event shows its text, choices and sources, and nothing of a match", async () => {
  await open("/event/great_fair");
  expect(fact("When it can happen")).toBe("about 1545 to 1550");
  expect(fact("How often in a match")).toBe("Up to 5 times, at least 50 years apart");
  expect(fact("Concerns")).toBe("Manden Kurufaba (Mali) and Đại Việt");
  screen.getByText("Merchants came from afar.");
  expect(article().textContent).toMatch("Whether it has, this page does not know.");
  expect(section("What it changes in a match")).toMatch("loses 10% of its tea");
  const choices = section("What Manden Kurufaba (Mali) can choose");
  expect(choices).toMatch("Hold itThis applies without an answer within 12 hours.Nothing else");
  expect(choices).toMatch(/Ban itThe relation between .* changes by −5\./);
  expect(section("Sources")).toBe("SourcesA ledger, https://example.org/ledger, p. 3");
  // It asked for public content only.
  expect(new Set(vi.mocked(request).mock.calls.map(([, path]) => path))).toEqual(
    new Set(["/api/catalogue", "/api/encyclopedia"]),
  );
  cleanup();
  await open("/event/quiet_year");
  expect(fact("When it can happen")).toBe("1600");
  expect(fact("How often in a match")).toBe("Once at most");
  expect(describeTimes(3, 0)).toBe("Up to 3 times");
});

test("a topic shows its paragraphs and sources", async () => {
  await open("/topic/great_wrong");
  screen.getByText("Topic of history");
  screen.getByText("It was done to many.");
  screen.getByText("They resisted it.");
  expect(section("Where the game differs from history")).toMatch("No rule stands for it.");
  expect(section("Sources")).toBe("SourcesTestimonies, https://example.org/testimonies");
  cleanup();
  await open("/topic/nothing");
  expect(heading().textContent).toBe("There is no such page");
});

test("goods, nations and technologies show what the content says about them", async () => {
  for (const [page, text] of [
    ["/good/tea", "People drank it hot."],
    ["/nation/mali", "Griots told its past."],
    ["/technology/fine_saw", "It cut thin boards."],
  ] as const) {
    await open(page);
    screen.getByText(text);
    cleanup();
  }
});

test("the index lists all pages, and the search says what it found", async () => {
  await open();
  expect(heading().textContent).toBe("Encyclopedia");
  expect(within(article()).getAllByRole("link")).toHaveLength(16);
  const box = screen.getByRole("searchbox", { name: "Search" });
  const type = (value: string) => fireEvent.change(box, { target: { value } });
  type("dai viet");
  expect(screen.getByRole("status").textContent).toBe("1 page found.");
  expect(screen.getAllByRole("region")).toHaveLength(1);
  type("saw");
  expect(screen.getByRole("status").textContent).toBe("3 pages found.");
  type(" zzz ");
  expect(screen.getByRole("status").textContent).toBe("Nothing found for “zzz”.");
  expect(describeResults("a", 1)).toBe("1 page found.");
  // Coming back finds the search as it was.
  type("saw");
  await follow("Fine saw");
  await follow("All pages and search");
  expect(screen.getByRole<HTMLInputElement>("searchbox").value).toBe("saw");
});

test("says so for a page that is not there, and tries again after a failure", async () => {
  await open("/good/gold");
  expect(heading().textContent).toBe("There is no such page");
  cleanup();
  for (const broken of ["/api/catalogue", "/api/encyclopedia"]) {
    vi.mocked(request).mockImplementation(async (_, path) => {
      if (path === broken) {
        throw new ApiError("internal");
      }
      return answerWith(path);
    });
    await open("/good/tea");
    expect(screen.getByRole("alert").textContent).toMatch("could not be loaded");
    vi.mocked(request).mockImplementation(async (_, path) => answerWith(path));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Try again" })));
    expect(screen.queryByRole("alert")).toBeNull();
    expect(heading().textContent).toBe("Tea");
    cleanup();
  }
});

test("says that it is loading", () => {
  vi.mocked(request).mockReturnValue(new Promise(() => {}));
  window.history.replaceState(null, "", "/encyclopedia/good/tea");
  const { unmount } = render(<Screen />);
  expect(screen.getByRole("status").textContent).toBe("The encyclopedia is loading…");
  unmount();
  for (const [, , , signal] of vi.mocked(request).mock.calls) {
    expect(signal?.aborted).toBe(true);
  }
});
