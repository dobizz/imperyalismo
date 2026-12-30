import { useEffect, useRef, useState } from "react";
import { Link } from "../../app/Link";
import { navigate } from "../../app/usePath";
import { request } from "../../net/api";
import { ReportForm } from "../admin/ReportForm";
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
      <p role="status">Loading the match…</p>
    ) : (
      <p role="alert">{problemText(error)}</p>
    );
  }
  return (
    <>
      <PageHeading>{match.name}</PageHeading>
      <p className="hint">
        {`${match.tutorial ? "Two days at most" : lengthText(match.duration_days)} · ${match.private ? "Private" : "Open to everyone"} · ${match.seats_taken} of ${match.max_seats} seats taken`}
      </p>
      <p role="status">{latest}</p>
      {error !== undefined && <p role="alert">{problemText(error)}</p>}
      {match.status === "cancelled" && <p className="notice">This match was cancelled.</p>}
      {match.status === "finished" && (
        <p className="notice">
          This match is over.{" "}
          {inMatch && match.ended_by && !match.tutorial && (
            <Link to={resultsPage(id)}>See the results</Link>
          )}
        </p>
      )}
      {canJoinLate && (
        <p className="notice">
          This match is in progress. If you join, you take over a nation of a computer player as it
          is. The game chooses which one.
        </p>
      )}
      {isUnderWay(match.status) && !canJoinLate && (
        <p className="notice">
          {own?.eliminated ? "You have lost this match. " : "This match has started. "}
          <Link to={mapPage(id)}>
            {own?.eliminated ? "See how it ended for you" : "Open the map"}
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
      <p>
        <Link to="/">All matches</Link>
      </p>
    </>
  );
}

function problemText(error: unknown): string {
  return isRefusal(error) ? explain(error) : "The game server cannot be reached. Trying again.";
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
    return match.status === "lobby" ? "Random nation" : "No nation";
  };
  return (
    <section aria-labelledby="players">
      <h3 id="players">Players</h3>
      <ol className="seats">
        {match.seats.map((seat) => (
          <li key={seat.seat_no} value={seat.seat_no}>
            <strong>{seatName(seat)}</strong>
            {seat.you && " (you)"} <span className="hint">{nationText(seat.nation)}</span>
            {seat.eliminated && " Has lost"}
            {seat.seat_no === match.winner && " Has won"}
          </li>
        ))}
      </ol>
    </section>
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
        Join this match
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
        <PageHeading>You are invited to a match</PageHeading>
        <p>It is private, so you see who plays once you have joined.</p>
        <JoinButton id={id} onJoined={onJoined} />
        <Link to="/">All matches</Link>
      </>
    );
  }
  return (
    <>
      <PageHeading>This match cannot be shown</PageHeading>
      <p>
        It may have started, been cancelled, or be private. To join a private match, use the invite
        link or code from its host.
      </p>
      <JoinForm />
      <Link to="/">All matches</Link>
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
      setResult("Copied.");
    } catch {
      // Browsers may refuse, and offer no clipboard at all without HTTPS.
      field.current?.select();
      setResult("Your browser did not allow it. The link is selected, so copy it yourself.");
    }
  }
  return (
    <section aria-labelledby="invite-others">
      <h3 id="invite-others">Invite others</h3>
      <label htmlFor="invite-link">Invite link</label>
      <div className="row">
        <input
          id="invite-link"
          ref={field}
          readOnly
          value={link}
          onFocus={(event) => event.currentTarget.select()}
        />
        <button type="button" className="button quiet" onClick={copy}>
          Copy link
        </button>
      </div>
      <p role="status">{result}</p>
      {match.invite_code && (
        <p>
          Or give them this code: <code>{match.invite_code}</code>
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
      <h3 id="actions">{match.is_host ? "Start or cancel" : "Before the start"}</h3>
      <p className="hint">
        {match.is_host
          ? "You are the host, so you start the match. Seats that nobody took stay empty."
          : "The match begins when the host starts it. Keep this page open to go to the map then."}
      </p>
      {asking ? (
        <Confirm busy={busy} onConfirm={leave} onKeep={() => setAsking(false)} />
      ) : (
        <div className="row">
          {match.is_host && (
            <button type="button" className="button" disabled={busy} onClick={start}>
              Start the match
            </button>
          )}
          <button
            type="button"
            className="button danger"
            disabled={busy}
            onClick={match.is_host ? () => setAsking(true) : leave}
          >
            {match.is_host ? "Cancel the match…" : "Leave the match"}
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
      <p id="cancel-effect">This ends the match for everyone in it and cannot be undone.</p>
      <div className="row">
        <button
          type="button"
          ref={keep}
          className="button quiet"
          aria-describedby="cancel-effect"
          onClick={props.onKeep}
        >
          Keep the match
        </button>
        <button
          type="button"
          className="button danger"
          disabled={props.busy}
          onClick={props.onConfirm}
        >
          Cancel it for everyone
        </button>
      </div>
    </>
  );
}
