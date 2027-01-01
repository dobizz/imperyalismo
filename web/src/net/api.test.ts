import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { loadTexts } from "../i18n";
import { PSEUDO, SOURCE } from "../i18n/languages";
import { ApiError, request } from "./api";

afterEach(() => vi.unstubAllGlobals());

function answer(response: Response) {
  const fetch = vi.fn(async () => response);
  vi.stubGlobal("fetch", fetch);
  return fetch;
}

// Nothing between the client and the server depends on the language. The pseudo-language has letters that no header may have.
describe.each([SOURCE, PSEUDO])("in the language %s", (language) => {
  beforeEach(() => loadTexts(language));
  afterEach(() => loadTexts(SOURCE));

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

  test("a refusal keeps its code and the time to wait", async () => {
    answer(
      Response.json({ error: "rate_limited" }, { status: 429, headers: { "Retry-After": "7" } }),
    );
    const refusal = await request("GET", "/api/x").catch((error: unknown) => error);
    expect(refusal).toBeInstanceOf(ApiError);
    expect(refusal).toMatchObject({
      code: "rate_limited",
      retryAfter: 7,
      message: "the server answered rate_limited",
    });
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
});
