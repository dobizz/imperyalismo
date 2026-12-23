import { useCallback, useEffect, useState } from "react";
import { request } from "../../net/api";

export interface User {
  /** Empty until the player has chosen one. */
  display_name: string;
  /** Empty if the provider gave none. */
  email: string;
}

export type Session =
  { status: "loading" | "failed" | "signed-out" } | { status: "signed-in"; user: User };

/** Asks the server who is signed in. Call `reload` after a change to the account. */
export function useSession(): { session: Session; reload: () => Promise<void> } {
  const [session, setSession] = useState<Session>({ status: "loading" });
  const reload = useCallback(async () => {
    try {
      const { user } = await request<{ user: User | null }>("GET", "/api/auth/session");
      setSession(user ? { status: "signed-in", user } : { status: "signed-out" });
    } catch {
      setSession({ status: "failed" });
    }
  }, []);
  useEffect(() => {
    reload();
  }, [reload]);
  return { session, reload };
}
