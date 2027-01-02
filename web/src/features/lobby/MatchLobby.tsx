import { useEffect, useRef, useState } from "react";
import { Link } from "../../app/Link";
import { navigate } from "../../app/usePath";
import { formatFacts, t } from "../../i18n";
import { Rich } from "../../i18n/Rich";
import { request } from "../../net/api";
import { ReportForm } from "../admin/ReportForm";
import { AGENTS } from "../agents/agents";
import { SeatLetter, SeatLetters } from "../match/SeatLetter";
import { resultsPage } from "../results/results";
import { forgetInvite, inviteLink, join, readInvite, useInvite } from "./invite";
import { JoinForm } from "./JoinForm";
import {
  type Details,
  explain,
  isRefusal,
  isUnderWay,
  lengthText,
  mapPage,
  matchApi,
  news,
  seatName,
} from "./lobby";
import { NationPicker } from "./NationPicker";
import { PageHeading } from "./PageHeading";
import { useAction } from "./useAction";
import { useNations } from "./useNations";
import { usePolled } from "./usePolled";

const PAUSE = 3_000;

/** One match before it starts. When it starts, everyone who watches this page goes to the map. */
export function MatchLobby({ id }: { id: string }) {
  const { data: match, error, update } = usePolled<Details>(matchApi(id), PAUSE);
  const { nations, nationName } = useNations();
  const latest = useWhatHappened(match, nationName);

  const own = match?.seats.find((seat) => seat.you);
  const inMatch = own !== undefined;
  const canJoinLate = match?.late_join && !inMatch;
  useEffect(() => {
    if (inMatch && readInvite()?.id === id) {
      forgetInvite();
    }
  }, [inMatch, id]);

  // Someone who is not in the match may lose sight of it, for example when it starts.
  if (isRefusal(error, "not_found")) {
    return <Unseen id={id} onJoined={update} />;
  }
  if (!match) {
    return error === undefined ? (
      <p role="status">{t("lobby.loadingTheMatch")}</p>
    ) : (
      <p role="alert">{problemText(error)}</p>
    );
  }
  return (
    <>
      <PageHeading>{match.name}</PageHeading>
      <p className="hint">
        {formatFacts([
          match.tutorial ? t("lobby.twoDaysAtMost") : lengthText(match.duration_days),
          match.private ? t("lobby.private") : t("lobby.openToEveryone"),
          t("lobby.ofSeatsTaken", { taken: match.seats_taken, seats: match.max_seats }),
        ])}
      </p>
      <p role="status">{latest}</p>
      {error !== undefined && <p role="alert">{problemText(error)}</p>}
      {match.status === "cancelled" && <p className="notice">{t("lobby.thisMatchWasCancelled")}</p>}
      {match.status === "finished" && (
        <p className="notice">
          {t("lobby.thisMatchIsOver")}{" "}
          {inMatch && match.ended_by && !match.tutorial && (
            <Link to={resultsPage(id)}>{t("lobby.seeTheResults")}</Link>
          )}
        </p>
      )}
      {match.suspended && <p className="notice">{t("lobby.thisMatchIsSuspendedBecause")}</p>}
      {canJoinLate && <p className="notice">{t("lobby.thisMatchIsInProgressIf")}</p>}
      {isUnderWay(match.status) && !canJoinLate && (
        <p className="notice">
          {own?.eliminated ? t("lobby.youHaveLostThisMatch") : t("lobby.thisMatchHasStarted")}{" "}
          <Link to={mapPage(id)}>
            {own?.eliminated ? t("lobby.seeHowItEndedForYou") : t("lobby.openTheMap")}
          </Link>
        </p>
      )}
      {!canJoinLate && <Seats match={match} nationName={nationName} />}
      {inMatch && <ReportForm match={id} seats={match.seats} />}
      {(match.status === "lobby" ? !inMatch : canJoinLate) && (
        <JoinButton id={id} onJoined={update} />
      )}
      {match.late_join && inMatch && <InviteLink match={match} />}
      {match.status === "lobby" && inMatch && (
        <>
          <NationPicker match={match} nations={nations} onChange={update} />
          <InviteLink match={match} />
          <Actions match={match} onChange={update} />
        </>
      )}
      {own && !own.eliminated && (match.status === "lobby" || isUnderWay(match.status)) && (
        <p>
          <Link to={AGENTS}>{t("agents.letAnAgentPlay")}</Link>
        </p>
      )}
      <p>
        <Link to="/">{t("lobby.allMatches")}</Link>
      </p>
    </>
  );
}

function problemText(error: unknown): string {
  return isRefusal(error) ? explain(error) : t("lobby.theGameServerCannotBeReached");
}

/** Follows the match: returns the latest news, and opens the map at the moment of the start. */
function useWhatHappened(match: Details | undefined, nationName: (key: string) => string): string {
  const [latest, setLatest] = useState("");
  const before = useRef<Details>(undefined);
  const name = useRef(nationName);
  name.current = nationName;
  useEffect(() => {
    const old = before.current;
    before.current = match;
    if (!old || !match) {
      return;
    }
    if (old.status === "lobby" && isUnderWay(match.status)) {
      navigate(mapPage(match.id));
    }
    const text = news(old, match, name.current);
    if (text) {
      setLatest(text);
    }
  }, [match]);
  return latest;
}

function Seats({ match, nationName }: { match: Details; nationName: (key: string) => string }) {
  const nationText = (key: string | null) => {
    if (key) {
      return nationName(key);
    }
    return match.status === "lobby" ? t("lobby.randomNation") : t("lobby.noNation");
  };
  return (
    <SeatLetters seats={match.seats}>
      <section aria-labelledby="players">
        <h3 id="players">{t("lobby.players")}</h3>
        <ol className="seats">
          {match.seats.map((seat) => (
            <li key={seat.seat_no} value={seat.seat_no}>
              {seat.nation && <SeatLetter nation={seat.nation} />}
              <Rich
                text={seat.you ? "lobby.seatOfYou" : "lobby.seatOf"}
                values={{ name: <strong>{seatName(seat)}</strong> }}
              />{" "}
              <span className="hint">{nationText(seat.nation)}</span>
              {seat.agent && <> {t("lobby.mayUseAnAgent")}</>}
              {seat.eliminated && <> {t("lobby.hasLost")}</>}
              {seat.seat_no === match.winner && <> {t("lobby.hasWon")}</>}
            </li>
          ))}
        </ol>
      </section>
    </SeatLetters>
  );
}

function JoinButton({ id, onJoined }: { id: string; onJoined: (match: Details) => void }) {
  const { busy, problem, run } = useAction();
  const invite = readInvite();
  const enter = () =>
    run(async () => {
      try {
        const joined = await join(id, invite?.id === id ? invite.code : undefined);
        if (isUnderWay(joined.status)) {
          forgetInvite();
          navigate(mapPage(id));
        } else {
          onJoined(joined);
        }
      } catch (error) {
        if (["not_found", "match_closed", "left_match"].some((code) => isRefusal(error, code))) {
          forgetInvite();
        }
        throw error;
      }
    });
  return (
    <>
      <button type="button" className="button" disabled={busy} onClick={enter}>
        {t("lobby.joinThisMatch")}
      </button>
      <p role="alert">{problem}</p>
    </>
  );
}

/** The server does not say whether a match is private, gone or was never there. */
function Unseen({ id, onJoined }: { id: string; onJoined: (match: Details) => void }) {
  const invite = useInvite();
  if (invite?.id === id) {
    return (
      <>
        <PageHeading>{t("lobby.youAreInvitedToAMatch")}</PageHeading>
        <p>{t("lobby.itIsPrivateSoYouSee")}</p>
        <JoinButton id={id} onJoined={onJoined} />
        <Link to="/">{t("lobby.allMatches")}</Link>
      </>
    );
  }
  return (
    <>
      <PageHeading>{t("lobby.thisMatchCannotBeShown")}</PageHeading>
      <p>{t("lobby.itMayHaveStartedBeenCancelled")}</p>
      <JoinForm />
      <Link to="/">{t("lobby.allMatches")}</Link>
    </>
  );
}

/** What the host gives to others. Anyone in a public match may share it. */
function InviteLink({ match }: { match: Details }) {
  const field = useRef<HTMLInputElement>(null);
  const [result, setResult] = useState("");
  if (match.private && !match.invite_code) {
    return null;
  }
  const link = inviteLink(match.id, match.invite_code);
  async function copy() {
    try {
      await navigator.clipboard.writeText(link);
      setResult(t("lobby.copied"));
    } catch {
      // Browsers may refuse, and offer no clipboard at all without HTTPS.
      field.current?.select();
      setResult(t("lobby.yourBrowserDidNotAllowIt"));
    }
  }
  return (
    <section aria-labelledby="invite-others">
      <h3 id="invite-others">{t("lobby.inviteOthers")}</h3>
      <label htmlFor="invite-link">{t("lobby.inviteLink")}</label>
      <div className="row">
        <input
          id="invite-link"
          ref={field}
          readOnly
          value={link}
          onFocus={(event) => event.currentTarget.select()}
        />
        <button type="button" className="button quiet" onClick={copy}>
          {t("lobby.copyLink")}
        </button>
      </div>
      <p role="status">{result}</p>
      {match.invite_code && (
        <p>
          {t("lobby.orGiveThemThisCode")} <code>{match.invite_code}</code>
        </p>
      )}
    </section>
  );
}

function Actions({ match, onChange }: { match: Details; onChange: (match: Details) => void }) {
  const { busy, problem, run } = useAction();
  const [asking, setAsking] = useState(false);
  const start = () =>
    run(async () => onChange(await request<Details>("POST", `${matchApi(match.id)}/start`)));
  const leave = () =>
    run(async () => {
      await request("DELETE", `${matchApi(match.id)}/seat`);
      navigate("/");
    });
  return (
    <section aria-labelledby="actions">
      <h3 id="actions">{match.is_host ? t("lobby.startOrCancel") : t("lobby.beforeTheStart")}</h3>
      <p className="hint">
        {match.is_host ? t("lobby.youAreTheHostSoYou") : t("lobby.theMatchBeginsWhenTheHost")}
      </p>
      {asking ? (
        <Confirm busy={busy} onConfirm={leave} onKeep={() => setAsking(false)} />
      ) : (
        <div className="row">
          {match.is_host && (
            <button type="button" className="button" disabled={busy} onClick={start}>
              {t("lobby.startTheMatch")}
            </button>
          )}
          <button
            type="button"
            className="button danger"
            disabled={busy}
            onClick={match.is_host ? () => setAsking(true) : leave}
          >
            {match.is_host ? t("lobby.cancelTheMatch") : t("lobby.leaveTheMatch")}
          </button>
        </div>
      )}
      <p role="alert">{problem}</p>
    </section>
  );
}

/** Asks the host once more, since cancelling throws the others out. */
function Confirm(props: { busy: boolean; onConfirm: () => void; onKeep: () => void }) {
  const keep = useRef<HTMLButtonElement>(null);
  // The button that had the focus is gone.
  useEffect(() => keep.current?.focus(), []);
  return (
    <>
      <p id="cancel-effect">{t("lobby.thisEndsTheMatchForEveryone")}</p>
      <div className="row">
        <button
          type="button"
          ref={keep}
          className="button quiet"
          aria-describedby="cancel-effect"
          onClick={props.onKeep}
        >
          {t("lobby.keepTheMatch")}
        </button>
        <button
          type="button"
          className="button danger"
          disabled={props.busy}
          onClick={props.onConfirm}
        >
          {t("lobby.cancelItForEveryone")}
        </button>
      </div>
    </>
  );
}
