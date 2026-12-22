import { screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";

afterEach(() => {
  document.body.innerHTML = "";
  vi.resetModules();
});

test("renders the app into #root", async () => {
  document.body.innerHTML = '<div id="root"></div>';
  await import("./main");
  expect(await screen.findByRole("heading", { name: "Imperyalismo" })).toBeTruthy();
});

test("fails clearly when #root is missing", async () => {
  await expect(import("./main")).rejects.toThrow("missing #root element");
});
