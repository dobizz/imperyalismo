import { afterEach, expect, test, vi } from "vitest";
import { request } from "../../net/api";
import { forgetInvite, inviteLink, join, joinWith, keepInvite, readInvite } from "./invite";
import { ID } from "./testMatch";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

afterEach(() => {
  vi.restoreAllMocks();
  window.sessionStorage.clear();
  window.history.replaceState(null, "", "/");
});

const open = (address: string) => window.history.replaceState(null, "", address);

test("an invite link holds the code where browsers do not send it", () => {
  expect(inviteLink(ID)).toBe(`${window.location.origin}/lobby/${ID}`);
  expect(new URL(inviteLink(ID, "CODE")).hash).toBe("#CODE");
});

test("keeps an invitation until it is used", () => {
  open(`/lobby/${ID}#CODE`);
  expect(readInvite()).toEqual({ id: ID, code: "CODE" });
  keepInvite();
  open("/?login=failed");
  keepInvite();
  expect(readInvite()).toEqual({ id: ID, code: "CODE" });
  forgetInvite();
  expect(readInvite()).toBeUndefined();
  expect(window.location.search).toBe("?login=failed");
});

test("forgets the code in the address too", () => {
  open(`/lobby/${ID}#CODE`);
  forgetInvite();
  expect(window.location.href).toBe(inviteLink(ID));
});

test.each(["", "null", "{", '{"id":1}', '{"id":"x"}'])("ignores %j in the storage", (text) => {
  window.sessionStorage.setItem("imperyalismo.invite", text);
  expect(readInvite()).toBeUndefined();
});

test("an address without a code is no invitation", () => {
  open(`/lobby/${ID}`);
  keepInvite();
  expect(readInvite()).toBeUndefined();
});

test("works in a browser that refuses storage", () => {
  for (const method of ["getItem", "setItem", "removeItem"] as const) {
    vi.spyOn(Storage.prototype, method).mockImplementation(() => {
      throw new Error("refused");
    });
  }
  expect(readInvite()).toBeUndefined();
  open(`/lobby/${ID}#CODE`);
  keepInvite();
  expect(readInvite()).toEqual({ id: ID, code: "CODE" });
  forgetInvite();
  expect(window.location.hash).toBe("");
});

test.each([
  [`  https://game.example/lobby/${ID}#CODE\n`, `/api/matches/${ID}/join`, { invite_code: "CODE" }],
  [`https://game.example/lobby/${ID}`, `/api/matches/${ID}/join`, {}],
  [" CODE ", "/api/matches/join", { invite_code: "CODE" }],
  ["", "/api/matches/join", { invite_code: "" }],
])("joins with %j", (text, path, body) => {
  joinWith(text);
  expect(request).toHaveBeenLastCalledWith("POST", path, body);
});

test("joins a public match without a code", () => {
  join(ID);
  expect(request).toHaveBeenLastCalledWith("POST", `/api/matches/${ID}/join`, {});
});
