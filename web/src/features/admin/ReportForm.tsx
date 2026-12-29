import { type FormEvent, useId, useState } from "react";
import { request } from "../../net/api";
import { type Seat, seatName } from "../lobby/lobby";
import { useAction } from "../lobby/useAction";
import { LONGEST, REFUSALS, REPORT_REASONS, reportApi } from "./moderation";
import { Outcome } from "./Outcome";

const keyOf = (seat: Seat) => `${seat.seat_no} ${seat.player}`;

/** Tells the moderators about another player of a match. It shows nothing if there is nobody else. */
export function ReportForm({ match, seats }: { match: string; seats: Seat[] }) {
  const id = useId();
  const { busy, problem, run } = useAction(REFUSALS);
  const [sent, setSent] = useState(false);
  // Not only the number: the seat can pass to somebody else while this page is open.
  const [chosen, setChosen] = useState<Seat>();
  const others = seats.filter((seat) => !seat.you && seat.controller === "human" && seat.player);
  // Whoever leaves stays chosen, or the list would change to another player without a word.
  const choices =
    chosen && !others.some((seat) => keyOf(seat) === keyOf(chosen)) ? [...others, chosen] : others;

  function send(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    run(async () => {
      await request("POST", reportApi(match), {
        seat_no: chosen?.seat_no,
        player: chosen?.player,
        reason: form.get("reason"),
        details: form.get("details"),
      });
      setSent(true);
    });
  }

  if (sent) {
    return <Outcome text="Thank you. The moderators will look at your report." />;
  }
  if (choices.length === 0) {
    return null;
  }
  return (
    <details>
      <summary>Report a player</summary>
      <form className="stack" onSubmit={send}>
        <label htmlFor={`${id}-player`}>Player</label>
        <select
          id={`${id}-player`}
          required
          value={chosen ? keyOf(chosen) : ""}
          onChange={(event) =>
            setChosen(choices.find((seat) => keyOf(seat) === event.target.value))
          }
        >
          <option value="">Choose a player</option>
          {choices.map((seat) => (
            <option key={keyOf(seat)} value={keyOf(seat)}>
              {seatName(seat)}
            </option>
          ))}
        </select>
        <label htmlFor={`${id}-reason`}>What is wrong?</label>
        <select id={`${id}-reason`} name="reason">
          {REPORT_REASONS.map(([reason, text]) => (
            <option key={reason} value={reason}>
              {text}
            </option>
          ))}
        </select>
        <label htmlFor={`${id}-details`}>What happened? You can leave this empty.</label>
        <textarea
          id={`${id}-details`}
          name="details"
          rows={4}
          aria-describedby={`${id}-hint ${id}-problem`}
        />
        <p id={`${id}-hint`} className="hint">
          {`At most ${LONGEST} characters. Only moderators read this. They also see your name, and private messages that this player sent you in this match. You will not hear what they decide.`}
        </p>
        <p id={`${id}-problem`} role="alert">
          {problem}
        </p>
        <button type="submit" className="button" disabled={busy}>
          Send the report
        </button>
      </form>
    </details>
  );
}
