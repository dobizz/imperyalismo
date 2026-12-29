import { useCallback, useEffect, useRef, useState } from "react";
import { request } from "../../net/api";

export interface User {
  /** Empty until the player has chosen one. */
  display_name: string;
  /** Empty if the provider gave none. */
  email: string;
}

export type Session =
  { status: "loading" | "failed" | "signed-out" } | { status: "signed-in"; user: User };

/**
 * Asks the server who is signed in. Call `reload` after a change to the account, and `end` once the
 * server has ended the session.
 */
export function useSession(): {
  session: Session;
  reload: () => Promise<void>;
  end: () => void;
} {
  const [session, setSession] = useState<Session>({ status: "loading" });
  // An answer from before the session ended must not bring it back.
  const ended = useRef(false);
  const reload = useCallback(async () => {
    try {
      const { user } = await request<{ user: User | null }>("GET", "/api/auth/session");
      if (!ended.current) {
        setSession(user ? { status: "signed-in", user } : { status: "signed-out" });
      }
    } catch {
      if (!ended.current) {
        setSession({ status: "failed" });
      }
    }
  }, []);
  const end = useCallback(() => {
    ended.current = true;
    setSession({ status: "signed-out" });
  }, []);
  useEffect(() => {
    reload();
  }, [reload]);
  return { session, reload, end };
}
