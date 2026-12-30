import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { PSEUDO } from "../../i18n/languages";
import { LanguageChoice } from "./LanguageChoice";

afterEach(() => vi.restoreAllMocks());

test("the language can be chosen while there are several", () => {
  const choose = vi.fn();
  render(<LanguageChoice choose={choose} />);
  const list = screen.getByLabelText<HTMLSelectElement>("Language of the game");
  expect(list.value).toBe("en");
  fireEvent.change(list, { target: { value: PSEUDO } });
  expect(choose).toHaveBeenCalledWith(PSEUDO);
});

test("a player with English alone is not asked", () => {
  vi.spyOn(Object, "entries").mockReturnValue([["en", { name: "English" }]]);
  const { container } = render(<LanguageChoice />);
  vi.restoreAllMocks();
  expect(container.innerHTML).toBe("");
});
