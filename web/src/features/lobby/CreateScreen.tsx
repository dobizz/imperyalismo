import type { FormEvent } from "react";
import { Link } from "../../app/Link";
import { navigate } from "../../app/usePath";
import { t } from "../../i18n";
import { request } from "../../net/api";
import { PremiumLink } from "../store/PremiumLink";
import { type Details, LEVELS, lobbyPage, MATCHES } from "./lobby";
import { PageHeading } from "./PageHeading";
import { useAction } from "./useAction";

const upTo = (from: number, to: number) =>
  Array.from({ length: to - from + 1 }, (_, i) => from + i);

/** Asks for the settings of a new match. The server decides whether they are possible. */
export function CreateScreen({ playerName }: { playerName: string }) {
  const { busy, problem, refusal, run } = useAction({
    premium_required: t("lobby.onlyAPremiumAccountCanHost"),
  });

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    run(async () => {
      const { id } = await request<Details>("POST", MATCHES, {
        name: form.get("name"),
        // An empty choice means a match without an end.
        duration_days: Number(form.get("duration")) || null,
        max_seats: Number(form.get("seats")),
        private: form.get("access") === "private",
        bots: LEVELS.flatMap(({ level }) => Array(Number(form.get(level))).fill(level)),
      });
      navigate(lobbyPage(id));
    });
  }

  return (
    <form onSubmit={submit} className="stack">
      <PageHeading>{t("lobby.createAMatch")}</PageHeading>
      <div>
        <label htmlFor="match-name">{t("lobby.nameOfTheMatch")}</label>
        <input
          id="match-name"
          name="name"
          autoComplete="off"
          defaultValue={t("lobby.matchOf", { playerName })}
        />
      </div>
      <div>
        <label htmlFor="duration">{t("lobby.length")}</label>
        <select id="duration" name="duration" defaultValue="7" aria-describedby="duration-hint">
          <option value="7">{t("lobby.n7Days")}</option>
          <option value="14">{t("lobby.n14Days")}</option>
          <option value="30">{t("lobby.n30Days")}</option>
          <option value="">{t("lobby.noEndPremium")}</option>
        </select>
        <p id="duration-hint" className="hint">
          {t("lobby.everyTimedMatchRunsFrom1500")}
        </p>
      </div>
      <div>
        <label htmlFor="seats">{t("lobby.seatsWithYoursAndThoseOf")}</label>
        <select id="seats" name="seats" defaultValue="8">
          {upTo(2, 16).map((n) => (
            <option key={n}>{n}</option>
          ))}
        </select>
      </div>
      <fieldset>
        <legend>{t("lobby.whoCanJoin")}</legend>
        <label className="choice">
          <input type="radio" name="access" value="public" defaultChecked /> {t("lobby.everyone")}
        </label>
        <label className="choice">
          <input type="radio" name="access" value="private" />{" "}
          {t("lobby.onlyPeopleWithTheInviteLink")}
        </label>
      </fieldset>
      <fieldset>
        <legend>{t("lobby.bots")}</legend>
        <div className="row">
          {LEVELS.map(({ level, name }) => (
            <div key={level}>
              <label htmlFor={level}>{name}</label>
              <select id={level} name={level} defaultValue="0">
                {upTo(0, 15).map((n) => (
                  <option key={n}>{n}</option>
                ))}
              </select>
            </div>
          ))}
        </div>
      </fieldset>
      <p role="alert">{problem}</p>
      <PremiumLink after={refusal} />
      <div className="row">
        <button type="submit" className="button" disabled={busy}>
          {t("lobby.createMatch")}
        </button>
        <Link to="/">{t("lobby.backToTheMatches")}</Link>
      </div>
    </form>
  );
}
