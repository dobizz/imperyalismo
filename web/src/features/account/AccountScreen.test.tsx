import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { ApiError, request } from "../../net/api";
import { AccountScreen } from "./AccountScreen";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

// It asks the server for something of its own, see its test.
vi.mock("../admin/OwnSanctions", () => ({
  OwnSanctions: ({ all }: { all?: boolean }) => (all ? "All decisions of the moderators" : ""),
}));

// The same.
vi.mock("./AlertsForm", () => ({
  AlertsForm: ({ email }: { email: string }) => `Alerts to ${email}`,
}));

afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

const alice = { display_name: "Lapulapu", email: "alice@example.com" };
const button = () => screen.getByRole<HTMLButtonElement>("button", { name: "Delete my account" });

function confirmWith(text: string) {
  fireEvent.change(screen.getByRole("textbox", { name: "Type DELETE to confirm" }), {
    target: { value: text },
  });
  fireEvent.click(button());
}

test("shows the account and offers the data", () => {
  render(<AccountScreen user={alice} onDeleted={vi.fn()} />);
  expect(screen.getByText(/Name: Lapulapu/).textContent).toMatch("Email: alice@example.com");
  expect(screen.getByText(/All decisions of the moderators/)).toBeTruthy();
  expect(screen.getByText(/Alerts to alice@example.com/)).toBeTruthy();
  const link = screen.getByRole("link", { name: "Download my data" });
  expect(link.getAttribute("href")).toBe("/api/account/export");
  const store = screen.getByRole("link", { name: "See, buy or cancel in the store" });
  expect(store.getAttribute("href")).toBe("/store");
  const agents = screen.getByRole("link", { name: "AI agents in your matches" });
  expect(agents.getAttribute("href")).toBe("/agents");
});

test("shows an account with nothing in it", () => {
  render(<AccountScreen user={{ display_name: "", email: "" }} onDeleted={vi.fn()} />);
  expect(screen.getByText(/not chosen yet/).textContent).toMatch("Email: not known");
});

test("deletes the account with what the player typed", async () => {
  vi.mocked(request).mockResolvedValue({ redirect: "/bye" });
  const onDeleted = vi.fn();
  render(<AccountScreen user={alice} onDeleted={onDeleted} />);
  confirmWith("DELETE");
  expect(button().disabled).toBe(true);
  await waitFor(() => expect(onDeleted).toHaveBeenCalledWith("/bye"));
  expect(request).toHaveBeenCalledExactlyOnceWith("POST", "/api/account/delete", {
    confirm: "DELETE",
  });
});

test.each([
  [new ApiError("not_confirmed"), "capital letters"],
  [new ApiError("not_signed_in"), "no longer signed in"],
  [new ApiError("internal"), "could not be deleted"],
  [new TypeError("offline"), "could not be deleted"],
])("explains %s and lets the player try again", async (error, text) => {
  vi.mocked(request).mockRejectedValue(error);
  const onDeleted = vi.fn();
  render(<AccountScreen user={alice} onDeleted={onDeleted} />);
  confirmWith("delete");
  await waitFor(() => expect(screen.getByRole("alert").textContent).toMatch(text));
  expect(button().disabled).toBe(false);
  expect(onDeleted).not.toHaveBeenCalled();
});
