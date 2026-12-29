import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { ApiError, request } from "../../net/api";
import { ID, seat } from "../lobby/testMatch";
import { ReportForm } from "./ReportForm";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

afterEach(() => {
  cleanup();
  vi.mocked(request).mockReset();
});

const seats = [
  seat(1, { player: "Alice", you: true }),
  seat(2, { player: "Mallory" }),
  seat(3, { player: null, controller: "bot", bot_level: "easy" }),
  seat(4, { player: null }),
  seat(5, { player: "Bob" }),
];
const player = () => screen.getByLabelText<HTMLSelectElement>("Player");
const choices = () => [...player().options].map((option) => option.text);
const choose = () => fireEvent.change(player(), { target: { value: "2 Mallory" } });
const send = () =>
  act(async () => fireEvent.click(screen.getByRole("button", { name: "Send the report" })));

test("sends the seat, the player who was seen in it and the reason", async () => {
  render(<ReportForm match={ID} seats={seats} />);
  choose();
  fireEvent.change(screen.getByLabelText("What is wrong?"), { target: { value: "abuse" } });
  fireEvent.change(screen.getByLabelText(/What happened/), { target: { value: "Bad words" } });
  await send();
  expect(request).toHaveBeenCalledExactlyOnceWith("POST", `/api/matches/${ID}/reports`, {
    seat_no: 2,
    player: "Mallory",
    reason: "abuse",
    details: "Bad words",
  });
  expect(screen.getByRole("status").textContent).toMatch("Thank you");
  expect(document.activeElement).toBe(screen.getByRole("status"));
});

test.each([
  ["already_reported", /already/],
  ["too_many_reports", /tomorrow/],
  ["seat_changed", /Somebody else/],
  ["internal", /did not work/],
])("explains %s and keeps the text", async (code, text) => {
  vi.mocked(request).mockRejectedValue(new ApiError(code));
  render(<ReportForm match={ID} seats={seats} />);
  choose();
  const details = screen.getByLabelText<HTMLTextAreaElement>(/What happened/);
  fireEvent.change(details, { target: { value: "Bad words" } });
  await send();
  expect(screen.getByRole("alert").textContent).toMatch(text);
  expect(details.value).toBe("Bad words");
});

test("offers the other people, and is not there without any", () => {
  const { rerender } = render(<ReportForm match={ID} seats={seats} />);
  expect(player().value).toBe("");
  expect(player().required).toBe(true);
  expect(choices()).toEqual(["Choose a player", "Mallory", "Bob"]);
  rerender(<ReportForm match={ID} seats={seats.slice(2, 4)} />);
  expect(document.body.textContent).toBe("");
});

test("a player who leaves stays chosen, and whoever takes the seat is not meant", async () => {
  const { rerender } = render(<ReportForm match={ID} seats={seats} />);
  choose();
  rerender(<ReportForm match={ID} seats={[seat(2, { player: "Carol" })]} />);
  expect(choices()).toEqual(["Choose a player", "Carol", "Mallory"]);
  expect(player().value).toBe("2 Mallory");
  await send();
  expect(vi.mocked(request).mock.lastCall?.[2]).toMatchObject({ seat_no: 2, player: "Mallory" });
});
