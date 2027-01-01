import { useEffect, useState } from "react";
import { AccountScreen } from "../features/account/AccountScreen";
import { Farewell } from "../features/account/Farewell";
import { LoginScreen } from "../features/account/LoginScreen";
import { NameForm } from "../features/account/NameForm";
import { STOP_PAGE, StopAlerts } from "../features/account/StopAlerts";
import { type User, useSession } from "../features/account/useSession";
import { CaseScreen } from "../features/admin/CaseScreen";
import { CasesScreen } from "../features/admin/CasesScreen";
import { CASES_PAGE } from "../features/admin/moderation";
import { OwnSanctions } from "../features/admin/OwnSanctions";
import { AgentsScreen } from "../features/agents/AgentsScreen";
import { AGENTS, AGENTS_GUIDE } from "../features/agents/agents";
import { GuideScreen } from "../features/agents/GuideScreen";
import { EncyclopediaScreen } from "../features/encyclopedia/EncyclopediaScreen";
import { INDEX, readPath } from "../features/encyclopedia/names";
import { TITLE } from "../features/encyclopedia/words";
import { CreateScreen } from "../features/lobby/CreateScreen";
import { keepInvite } from "../features/lobby/invite";
import { LobbyScreen } from "../features/lobby/LobbyScreen";
import { MatchLobby } from "../features/lobby/MatchLobby";
import { PageHeading } from "../features/lobby/PageHeading";
import { MatchScreen } from "../features/match/MatchScreen";
import { ResultsScreen } from "../features/results/ResultsScreen";
import { OwnPurchases } from "../features/store/OwnPurchases";
import { StoreScreen } from "../features/store/StoreScreen";
import { STORE } from "../features/store/store";
import { STORE_TITLE } from "../features/store/words";
import { request } from "../net/api";
import { leave } from "../net/leave";
import "./app.css";
import { t } from "../i18n";
import { Link } from "./Link";
import { SkipLink } from "./SkipLink";
import { usePath } from "./usePath";

const uuid = "[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}";
const MAP = new RegExp(`^/match(?:/(${uuid}))?$`);
const LOBBY = new RegExp(`^/lobby/(${uuid})$`);
const RESULTS = new RegExp(`^/results/(${uuid})$`);
const CASE = new RegExp(`^/admin/cases/(${uuid})$`);

export function App() {
  const path = usePath();
  if (path === STOP_PAGE) {
    return <StopAlerts />;
  }
  const map = MAP.exec(path);
  // The map fills the page, so a match has no shell.
  return map ? <MatchScreen key={path} id={map[1]} /> : <Shell path={path} />;
}

/** The frame around every page except the match, and the choice of page. */
function Shell({ path }: { path: string }) {
  const { session, reload, end } = useSession();
  const [signingOut, setSigningOut] = useState(false);
  const [farewell, setFarewell] = useState("");
  // Before the player follows a link to sign in, and so leaves this address.
  // biome-ignore lint/correctness/useExhaustiveDependencies: the path says when to look again.
  useEffect(keepInvite, [path]);
  if (farewell) {
    return (
      <main id="content" className="shell">
        <h1>{t("app.imperyalismo")}</h1>
        <Farewell next={farewell} />
      </main>
    );
  }
  return (
    <div className="shell">
      <SkipLink />
      {session.status === "signed-in" && (
        <nav aria-label={t("app.account")}>
          <span>{session.user.display_name || t("app.newPlayer")}</span>
          <Link to="/">{t("app.home")}</Link>
          <Link to={INDEX}>{TITLE}</Link>
          <Link to={STORE}>{STORE_TITLE}</Link>
          <Link to="/account">{t("app.account")}</Link>
          {session.user.moderator && <Link to={CASES_PAGE}>{t("app.cases")}</Link>}
          <SignOut busy={signingOut} onBusy={setSigningOut} onSignedOut={end} />
        </nav>
      )}
      {session.status === "barred" && (
        <nav aria-label={t("app.account")}>
          <SignOut busy={signingOut} onBusy={setSigningOut} onSignedOut={end} />
        </nav>
      )}
      <main id="content" tabIndex={-1}>
        <h1>{t("app.imperyalismo")}</h1>
        <p>{t("app.aRealTimeStrategyGameOf")}</p>
        {session.status === "loading" && <p role="status">{t("app.checkingWhoIsSignedIn")}</p>}
        {session.status === "failed" && (
          <>
            <p role="alert">{t("app.theGameServerCannotBeReached")}</p>
            <button type="button" className="button" onClick={reload}>
              {t("app.tryAgain")}
            </button>
          </>
        )}
        {session.status === "signed-out" && <LoginScreen />}
        {session.status === "barred" && !signingOut && (
          <>
            <h2>{t("app.youCannotPlayNow")}</h2>
            <OwnSanctions />
            <OwnPurchases />
          </>
        )}
        {signingOut && <p role="status">{t("app.signingOut")}</p>}
        {/* Without its page the client asks for nothing more that needs the session. */}
        {session.status === "signed-in" && !signingOut && (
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
  // Also open without a name, so that nobody pays without a way to stop it.
  if (path === STORE) {
    return <StoreScreen />;
  }
  // The same, so that an agent can always be stopped.
  if (path === AGENTS) {
    return <AgentsScreen />;
  }
  if (path === AGENTS_GUIDE) {
    return <GuideScreen />;
  }
  if (!user.display_name) {
    return <NameForm onSaved={reload} />;
  }
  if (path === "/") {
    return (
      <>
        <OwnSanctions Level="h2" />
        <LobbyScreen />
      </>
    );
  }
  if (readPath(path)) {
    return <EncyclopediaScreen path={path} />;
  }
  if (path === "/lobby/new") {
    return <CreateScreen playerName={user.display_name} />;
  }
  // The server decides who is a moderator. For all others there is nothing here.
  if (user.moderator && path === CASES_PAGE) {
    return <CasesScreen />;
  }
  const [, account] = CASE.exec(path) ?? [];
  if (user.moderator && account) {
    return <CaseScreen key={account} account={account} />;
  }
  const [, over] = RESULTS.exec(path) ?? [];
  if (over) {
    return <ResultsScreen key={over} id={over} />;
  }
  const [, match] = LOBBY.exec(path) ?? [];
  return match ? (
    <MatchLobby key={match} id={match} />
  ) : (
    <PageHeading>{t("app.thereIsNoSuchPage")}</PageHeading>
  );
}

interface SignOutProps {
  busy: boolean;
  onBusy: (busy: boolean) => void;
  onSignedOut: () => void;
}

function SignOut({ busy, onBusy, onSignedOut }: SignOutProps) {
  const [failed, setFailed] = useState(false);
  async function signOut() {
    setFailed(false);
    onBusy(true);
    try {
      const { redirect } = await request<{ redirect: string }>("POST", "/api/auth/logout");
      onSignedOut();
      // The issuer has a session of its own, which ends at this address.
      leave(redirect);
    } catch {
      setFailed(true);
    }
    onBusy(false);
  }
  return (
    <>
      <button type="button" className="button quiet" disabled={busy} onClick={signOut}>
        {t("app.signOut")}
      </button>
      {failed && <span role="alert">{t("app.signingOutDidNotWorkPlease")}</span>}
    </>
  );
}
