import { expect, expectTypeOf, test } from "vitest";
import { compose, namesOf, parse, type Rules, type ValuesOf } from "./message";

/** Like Polish: one, few and many. */
const rules: Rules = {
  plural: (count) => (count === 1 ? "one" : count % 10 > 1 && count % 10 < 5 ? "few" : "other"),
  number: (value) => `<${value}>`,
};
const say = (text: string, values: Record<string, unknown> = {}) =>
  compose(parse(text), values, rules).join("");

test.each([
  ["Buy", {}, "Buy"],
  ["Buy {goods} at {price}.", { goods: "tea", price: 5 }, "Buy tea at <5>."],
  ["{n, plural, one {# unit} other {# units}}", { n: 1 }, "<1> unit"],
  ["{n, plural, one {# unit} few {# uf} other {# units}} here", { n: 3 }, "<3> uf here"],
  ["{n, plural, one {# unit} other {# units}}", { n: 3 }, "<3> units"],
  ["{n, plural, =0 {No units} one {# unit} other {# units}}", { n: 0 }, "No units"],
  ["{s, select, buy {Buy at {p}} other {Sell at {p}}}", { s: "buy", p: "1" }, "Buy at 1"],
  ["{s, select, buy {Buy at {p}} other {Sell at {p}}}", { s: "x", p: "1" }, "Sell at 1"],
  ["{n, plural, one {{who} has #} other {{who} have #}}", { n: 2, who: "we" }, "we have <2>"],
  ["No # here", {}, "No # here"],
])("says %s with %o", (text, values, said) => {
  expect(say(text, values)).toBe(said);
});

test("values that are no text stay apart, and text around them is one piece", () => {
  const link = { page: 1 };
  const parts = parse("{n, plural, one {One} other {#}} for {link}");
  expect(compose<unknown>(parts, { n: 1, link }, rules)).toEqual(["One for ", link]);
});

test.each([
  "{",
  "{a",
  "{a b}",
  "}",
  "{a, number}",
  "{a, plural, one {x}}",
  "{a, plural, other {x}",
  "{a, plural, other x}",
])("refuses %s", (text) => {
  expect(() => parse(text)).toThrow("broken message");
});

test("knows the names in a message, also in its branches", () => {
  const text = "{b} {n, plural, one {{a}} other {{c} and {a} of}} {b}";
  expect(namesOf(parse(text))).toEqual(["a", "b", "c", "n"]);
});

test("the types know which values a message needs", () => {
  type Goods = ValuesOf<"Buy {goods} at {price}.">;
  expectTypeOf<Goods>().toEqualTypeOf<{
    readonly goods: string | number;
    readonly price: string | number;
  }>();
  type Units = ValuesOf<"{who} has {count, plural, one {# unit} other {# units of {kind}}}">;
  expectTypeOf<Units>().toEqualTypeOf<{
    readonly who: string | number;
    readonly count: number;
    readonly kind: string | number;
  }>();
  expectTypeOf<keyof ValuesOf<"Buy">>().toEqualTypeOf<never>();
});
