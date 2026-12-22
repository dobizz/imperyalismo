import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test } from "vitest";
import { LoginScreen } from "./LoginScreen";

afterEach(() => {
  cleanup();
  window.history.replaceState(null, "", "/");
});

test("offers each provider and returns to the same page", () => {
  window.history.replaceState(null, "", "/account?login=x");
  render(<LoginScreen />);
  const links = screen.getAllByRole("link").map((a) => [a.textContent, a.getAttribute("href")]);
  expect(links).toEqual([
    ["Continue with Google", "/api/auth/login?return_to=%2Faccount&provider=google"],
    ["Continue with Microsoft", "/api/auth/login?return_to=%2Faccount&provider=microsoft"],
    ["Continue with Apple", "/api/auth/login?return_to=%2Faccount&provider=apple"],
    ["Other ways to sign in", "/api/auth/login?return_to=%2Faccount"],
  ]);
});

test.each([
  ["failed", /did not work/],
  ["cancelled", /cancelled/],
  ["blocked", /cannot sign in/],
  ["unavailable", /cannot be reached/],
])("explains a login that ended as %s", (reason, text) => {
  window.history.replaceState(null, "", `/?login=${reason}`);
  render(<LoginScreen />);
  expect(screen.getByRole("alert").textContent).toMatch(text);
});

test.each(["", "?login=toString", "?login=Your+account+was+hacked"])(
  "shows no message for %j",
  (query) => {
    window.history.replaceState(null, "", `/${query}`);
    render(<LoginScreen />);
    expect(screen.queryByRole("alert")).toBeNull();
  },
);
