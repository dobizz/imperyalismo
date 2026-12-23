import { useState } from "react";
import { AccountScreen } from "../features/account/AccountScreen";
import { Farewell } from "../features/account/Farewell";
import { LoginScreen } from "../features/account/LoginScreen";
import { NameForm } from "../features/account/NameForm";
import { type User, useSession } from "../features/account/useSession";
import { MatchScreen } from "../features/match/MatchScreen";
import { request } from "../net/api";
import { leave } from "../net/leave";
import "./app.css";
import { Link } from "./Link";
import { usePath } from "./usePath";

export function App() {
  const path = usePath();
  // The map fills the page, so a match has no shell.
  return path === "/match" ? <MatchScreen /> : <Shell path={path} />;
}

/** The frame around every page except the match, and the choice of page. */
function Shell({ path }: { path: string }) {
  const { session, reload } = useSession();
  const [farewell, setFarewell] = useState("");
  if (farewell) {
    return (
      <main className="shell">
        <h1>Imperyalismo</h1>
        <Farewell next={farewell} />
      </main>
    );
  }
  return (
    <div className="shell">
      {session.status === "signed-in" && (
        <nav aria-label="Account">
          <span>{session.user.display_name || "New player"}</span>
          <Link to="/">Home</Link>
          <Link to="/account">Account</Link>
          <SignOut />
        </nav>
      )}
      <main>
        <h1>Imperyalismo</h1>
        <p>A real-time strategy game of trade, diplomacy and war, starting in 1500.</p>
        {session.status === "loading" && <p role="status">Checking who is signed in…</p>}
        {session.status === "failed" && (
          <>
            <p role="alert">The game server cannot be reached.</p>
            <button type="button" className="button" onClick={reload}>
              Try again
            </button>
          </>
        )}
        {session.status === "signed-out" && <LoginScreen />}
        {session.status === "signed-in" && (
          <Page path={path} user={session.user} reload={reload} onDeleted={setFarewell} />
        )}
      </main>
    </div>
  );
}

interface PageProps {
  path: string;
  user: User;
  reload: () => Promise<void>;
  onDeleted: (next: string) => void;
}

/** A page that needs a signed-in player. */
function Page({ path, user, reload, onDeleted }: PageProps) {
  // Also open to a player without a name, who may want to leave instead.
  if (path === "/account") {
    return <AccountScreen user={user} onDeleted={onDeleted} />;
  }
  if (!user.display_name) {
    return <NameForm onSaved={reload} />;
  }
  if (path !== "/") {
    return <h2>There is no such page</h2>;
  }
  return <h2>Welcome</h2>;
}

function SignOut() {
  const [failed, setFailed] = useState(false);
  async function signOut() {
    try {
      // The issuer has a session of its own, which ends at the address in the answer.
      leave((await request<{ redirect: string }>("POST", "/api/auth/logout")).redirect);
    } catch {
      setFailed(true);
    }
  }
  return (
    <>
      <button type="button" className="button quiet" onClick={signOut}>
        Sign out
      </button>
      {failed && <span role="alert">Signing out did not work. Please try again.</span>}
    </>
  );
}
