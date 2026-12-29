import { useNations } from "../lobby/useNations";
import { problemText } from "./CasesScreen";
import { type Evidence, evidenceApi, type MatchRef, moment } from "./moderation";
import { useLoaded } from "./useLoaded";

/** What the server has about one player in one match. It has no hidden state of the match, only what the player did. */
export function EvidenceOf({ account, match }: { account: string; match: MatchRef }) {
  const { data, error } = useLoaded<Evidence>(evidenceApi(account, match.id));
  const { nationName } = useNations();
  if (!data) {
    return error === undefined ? (
      <p role="status">Loading the evidence…</p>
    ) : (
      <p role="alert">{problemText(error)}</p>
    );
  }
  const commands = data.commands.map(
    (c) =>
      `${c.count.toLocaleString("en")} orders by ${c.source}, from tick ${c.first_tick} (${moment(c.first_at)}) to ${c.last_tick} (${moment(c.last_at)})`,
  );
  return (
    <section aria-label={`Evidence from ${match.name}`}>
      <p>
        {`Match: ${data.match.status}, tick ${data.tick}. `}
        {data.seat_no === null
          ? "The player has left it."
          : `Seat ${data.seat_no}, ${data.nation ? nationName(data.nation) : "no nation yet"}.`}
      </p>
      {data.log_gone && <p>The orders and messages were removed a while after the match ended.</p>}
      <ul>
        {commands.map((text) => (
          <li key={text}>{text}</li>
        ))}
      </ul>
      {!data.log_gone && (
        <p className="hint">
          {`${data.hashes} state hashes were recorded. An operator can compare them with a replay: `}
          <code>go run ./cmd/replay {data.match.id}</code>
        </p>
      )}
      <h5>Messages of the player</h5>
      <p className="hint">
        Those to everybody, and private ones to players who reported them in this match.
      </p>
      {data.chat.length === 0 && <p>None.</p>}
      <ul className="timeline">
        {data.chat.map((line, i) => (
          // biome-ignore lint/suspicious/noArrayIndexKey: the list never changes, and two lines can be alike.
          <li key={i}>
            <span className="hint">
              {moment(line.sent_at)}
              {line.private && " · Private"}
            </span>{" "}
            {line.text}
          </li>
        ))}
      </ul>
    </section>
  );
}
