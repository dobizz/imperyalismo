import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test } from "vitest";
import { AboutNames } from "./NameLink";
import { hasMark, mark, namesIn, partsOf, plain, readPath } from "./names";
import { wrongNames } from "./testNames";

afterEach(cleanup);

const tea = mark("good", "tea", "Tea");
const ore = mark("good", "iron_ore", "Iron ore");
const mali = mark("nation", "mali", "Mali");
const links = () =>
  screen.queryAllByRole("link").map((link) => [link.textContent, link.getAttribute("href")]);

test("a mark goes through sentences, small letters and sorting", () => {
  const words = `${mali} sells 5 ${ore.toLowerCase()}.`;
  expect(hasMark(words)).toBe(true);
  expect(partsOf(words)).toEqual([
    { page: "nation/mali", name: "Mali" },
    " sells 5 ",
    { page: "good/iron_ore", name: "iron ore" },
    ".",
  ]);
  expect(plain(words)).toBe("Mali sells 5 iron ore.");
  expect(partsOf("no names")).toEqual(["no names"]);
  expect(namesIn(`${tea}, ${ore}, ${tea}`)).toHaveLength(2);
  expect([tea, mali, ore].sort((a, b) => a.localeCompare(b))).toEqual([ore, mali, tea]);
  expect(tea.localeCompare("Tea")).toBe(0);
});

test("only addresses of the encyclopedia are pages of it", () => {
  expect(readPath("/encyclopedia")).toEqual({ key: "" });
  expect(readPath("/encyclopedia/good/iron_ore")).toEqual({ kind: "good", key: "iron_ore" });
  for (const path of ["/", "/encyclopedia/", "/encyclopedia/ship/x", "/encyclopedia/good/A b"]) {
    expect(readPath(path)).toBeUndefined();
  }
});

test("every element shows a name as a link, without being told", () => {
  render(
    <>
      <p title={`About ${mali}`}>
        {mali} sells {tea}
      </p>
      <ul>
        {[1, 2].map((n) => (
          <li key={n}>
            {[tea, " and more"]}
            {n}
          </li>
        ))}
      </ul>
      {/* A fragment is no element, and still works. */}
      {ore}
    </>,
  );
  expect(links()).toEqual([
    ["Mali", "/encyclopedia/nation/mali"],
    ["Tea", "/encyclopedia/good/tea"],
    ["Tea", "/encyclopedia/good/tea"],
    ["Tea", "/encyclopedia/good/tea"],
    ["Iron ore", "/encyclopedia/good/iron_ore"],
  ]);
  expect(screen.getByTitle("About Mali").textContent).toBe("Mali sells Tea");
});

test("outside a match a name goes to the address of its page", () => {
  render(<p>{tea}</p>);
  act(() => void fireEvent.click(screen.getByRole("link")));
  expect(window.location.pathname).toBe("/encyclopedia/good/tea");
  window.history.replaceState(null, "", "/");
});

test("what cannot hold a link shows the bare name, with a link beside it", () => {
  render(
    <form>
      <button type="button">Ask {mali}</button>
      <AboutNames text={`Ask ${mali}`} />
      <select aria-label="Good">
        <option>{tea}</option>
        <option>{ore}</option>
      </select>
      <AboutNames text={`${tea} for ${mali}`} />
      <AboutNames text="no name" />
      <span className="unseen">{ore}</span>
    </form>,
  );
  expect(screen.getByRole("button").textContent).toBe("Ask Mali");
  expect(screen.getAllByRole("link", { name: "About Mali" })).toHaveLength(2);
  expect(links()).toEqual([
    ["About", "/encyclopedia/nation/mali"],
    ["Tea", "/encyclopedia/good/tea"],
    ["Mali", "/encyclopedia/nation/mali"],
  ]);
  expect(wrongNames(document.body)).toEqual([]);
});

// These build their elements by hand, because the check would fail the test itself.
test.each([
  ["a name in a button alone", '<li><button data-names="good/tea">Tea</button></li>', "near it"],
  [
    "the chosen name in a list",
    '<form><select><option data-names="good/tea">Tea</option></select></form><a href="/encyclopedia/good/tea">Tea</a>',
    "near it",
  ],
  ["a link in a button", '<button><a href="/x">Tea</a></button>', "cannot hold it"],
  ["a link that nobody sees", '<p class="unseen"><a href="/x">Tea</a></p>', "cannot hold it"],
  ["a bare name", `<p>${tea}</p>`, "bare"],
])("the check of all tests finds %s", (_, html, problem) => {
  const body = document.createElement("body");
  body.innerHTML = html;
  expect(wrongNames(body)).toEqual([expect.stringContaining(problem)]);
});

test("the names of the content reach the screen only with their marks", () => {
  // Whoever asks the server for names elsewhere would get them without marks, and no test would notice.
  const files = import.meta.glob<string>("../../**/*.{ts,tsx}", {
    query: "?raw",
    import: "default",
    eager: true,
  });
  const using = (pattern: RegExp) =>
    Object.entries(files)
      .filter(([path, text]) => !/\/(test\w*|[\w.]+\.test)\.tsx?$/.test(path) && pattern.test(text))
      .map(([path]) => path.replace(/^.*\//, ""));
  expect(using(/["'`]\/api\/catalogue/)).toEqual(["catalogue.ts"]);
  expect(using(/["'`]\/api\/nations/)).toEqual(["useNations.ts"]);
  expect(using(/["'`]\/api\/encyclopedia/)).toEqual(["data.ts"]);
  expect(using(/\bnewCatalogue\(sent\)/)).toEqual(["catalogue.ts"]);
  // Marks are taken off only for the title and the search of the encyclopedia, and by the runtime.
  expect(using(/\bplain\(/).sort()).toEqual(["Encyclopedia.tsx", "linkNames.ts", "search.ts"]);
});
