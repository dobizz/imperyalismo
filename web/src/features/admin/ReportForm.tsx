import { type FormEvent, useId, useState } from "react";
import { t } from "../../i18n";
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
    return <Outcome text={t("admin.thankYouTheModeratorsWillLook")} />;
  }
  if (choices.length === 0) {
    return null;
  }
  return (
    <details>
      <summary>{t("admin.reportAPlayer")}</summary>
      <form className="stack" onSubmit={send}>
        <label htmlFor={`${id}-player`}>{t("admin.player")}</label>
        <select
          id={`${id}-player`}
          required
          value={chosen ? keyOf(chosen) : ""}
          onChange={(event) =>
            setChosen(choices.find((seat) => keyOf(seat) === event.target.value))
          }
        >
          <option value="">{t("admin.chooseAPlayer")}</option>
          {choices.map((seat) => (
            <option key={keyOf(seat)} value={keyOf(seat)}>
              {seatName(seat)}
            </option>
          ))}
        </select>
        <label htmlFor={`${id}-reason`}>{t("admin.whatIsWrong")}</label>
        <select id={`${id}-reason`} name="reason">
          {REPORT_REASONS.map(([reason, text]) => (
            <option key={reason} value={reason}>
              {text}
            </option>
          ))}
        </select>
        <label htmlFor={`${id}-details`}>{t("admin.whatHappenedYouCanLeaveThis")}</label>
        <textarea
          id={`${id}-details`}
          name="details"
          rows={4}
          aria-describedby={`${id}-hint ${id}-problem`}
        />
        <p id={`${id}-hint`} className="hint">
          {t("admin.atMostCharactersOnlyModeratorsRead", { most: LONGEST })}
        </p>
        <p id={`${id}-problem`} role="alert">
          {problem}
        </p>
        <button type="submit" className="button" disabled={busy}>
          {t("admin.sendTheReport")}
        </button>
      </form>
    </details>
  );
}
