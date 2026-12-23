import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { ApiError, request } from "../../net/api";
import { NameForm } from "./NameForm";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

const field = () => screen.getByRole("textbox", { name: "Name" });
const button = () => screen.getByRole<HTMLButtonElement>("button", { name: "Save name" });

function submit(name: string) {
  fireEvent.change(field(), { target: { value: name } });
  fireEvent.click(button());
}

test("sends the name as typed, since the server decides", async () => {
  const onSaved = vi.fn(async () => {});
  render(<NameForm onSaved={onSaved} />);
  submit(" x ");
  expect(button().disabled).toBe(true);
  await waitFor(() => expect(onSaved).toHaveBeenCalledOnce());
  expect(request).toHaveBeenCalledWith("PUT", "/api/account/name", { name: " x " });
  await waitFor(() => expect(button().disabled).toBe(false));
});

test.each([
  [new ApiError("name_too_short"), "too short"],
  [new ApiError("name_too_long"), "too long"],
  [new ApiError("name_characters"), "character"],
  [new ApiError("name_blocked"), "not allowed"],
  [new ApiError("name_taken"), "Another player"],
  [new ApiError("not_signed_in"), "no longer signed in"],
  [new ApiError("internal"), "could not be saved"],
  [new TypeError("offline"), "could not be saved"],
])("explains %s", async (error, text) => {
  vi.mocked(request).mockRejectedValue(error);
  const onSaved = vi.fn();
  render(<NameForm onSaved={onSaved} />);
  expect(field().getAttribute("aria-invalid")).toBe("false");
  submit("Lapulapu");
  await waitFor(() => expect(screen.getByRole("alert").textContent).toMatch(text));
  expect(field().getAttribute("aria-invalid")).toBe("true");
  expect(button().disabled).toBe(false);
  expect(onSaved).not.toHaveBeenCalled();
});
