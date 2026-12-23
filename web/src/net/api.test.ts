import { afterEach, expect, test, vi } from "vitest";
import { ApiError, request } from "./api";

afterEach(() => vi.unstubAllGlobals());

function answer(response: Response) {
  const fetch = vi.fn(async () => response);
  vi.stubGlobal("fetch", fetch);
  return fetch;
}

test("returns the answer", async () => {
  const fetch = answer(Response.json({ user: null }));
  expect(await request("GET", "/api/x")).toEqual({ user: null });
  expect(fetch).toHaveBeenCalledWith("/api/x", { method: "GET" });
});

test("sends JSON and accepts an empty answer", async () => {
  const fetch = answer(new Response(null, { status: 204 }));
  expect(await request("PUT", "/api/x", { name: "a" })).toBeUndefined();
  expect(fetch).toHaveBeenCalledWith("/api/x", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: '{"name":"a"}',
  });
});

test.each([
  ["a code", Response.json({ error: "name_taken" }, { status: 409 }), "name_taken"],
  ["JSON without a code", Response.json(null, { status: 500 }), "internal"],
  ["a page of a proxy", new Response("<html>", { status: 502 }), "internal"],
])("reports a refusal with %s", async (_, response, code) => {
  answer(response);
  await expect(request("GET", "/api/x")).rejects.toEqual(new ApiError(code));
});

test.each([
  ["7", 7],
  ["Wed, 21 Oct 2015 07:28:00 GMT", undefined],
])("reports how long the server asks to wait: %s", async (header, seconds) => {
  answer(
    Response.json({ error: "rate_limited" }, { status: 429, headers: { "Retry-After": header } }),
  );
  await expect(request("GET", "/api/x")).rejects.toMatchObject({ retryAfter: seconds });
});
