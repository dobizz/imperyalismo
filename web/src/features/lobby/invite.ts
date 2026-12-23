import { useSyncExternalStore } from "react";
import { subscribe } from "../../app/usePath";
import { request } from "../../net/api";
import { type Details, lobbyPage, MATCHES, matchApi } from "./lobby";

/** An invitation to one match. */
export interface Invite {
  id: string;
  code: string;
}

const KEY = "imperyalismo.invite";
const LINK = /\/lobby\/([0-9a-f-]{36})(?:#(\w*))?$/;

/** The code goes after "#", which browsers do not send, so it stays out of logs. */
export function inviteLink(id: string, code = ""): string {
  return window.location.origin + lobbyPage(id) + (code && `#${code}`);
}

/** Returns the invitation in the address bar, or else the one that this tab remembers. */
export function readInvite(): Invite | undefined {
  const [, id, code] = LINK.exec(window.location.pathname + window.location.hash) ?? [];
  if (id && code) {
    return { id, code };
  }
  try {
    const kept = JSON.parse(window.sessionStorage.getItem(KEY) ?? "null");
    if (typeof kept?.id === "string" && typeof kept.code === "string") {
      return { id: kept.id, code: kept.code };
    }
  } catch {
    // The browser refuses storage, or something else wrote there.
  }
  return undefined;
}

/** readInvite, and again when the player opens an invite link in the same tab. */
export function useInvite(): Invite | undefined {
  useSyncExternalStore(subscribe, () => window.location.hash);
  return readInvite();
}

/** Remembers an invitation in the address bar, because signing in loses the part after "#". */
export function keepInvite() {
  const invite = readInvite();
  if (invite) {
    try {
      window.sessionStorage.setItem(KEY, JSON.stringify(invite));
    } catch {
      // Without storage the player must open the link again after signing in.
    }
  }
}

/** Forgets the invitation once it is used or refused, also in the address bar. */
export function forgetInvite() {
  try {
    window.sessionStorage.removeItem(KEY);
  } catch {
    // Nothing was stored.
  }
  if (window.location.hash) {
    window.history.replaceState(null, "", window.location.pathname);
  }
}

/** Joins a match with what the player pasted: an invite link or only a code. */
export function joinWith(text: string): Promise<Details> {
  const pasted = text.trim();
  const [, id, code] = LINK.exec(pasted) ?? [];
  if (id) {
    return join(id, code);
  }
  return request<Details>("POST", `${MATCHES}/join`, { invite_code: pasted });
}

/** Joins a match. A public one needs no code. */
export function join(id: string, code?: string): Promise<Details> {
  return request<Details>("POST", `${matchApi(id)}/join`, code ? { invite_code: code } : {});
}
