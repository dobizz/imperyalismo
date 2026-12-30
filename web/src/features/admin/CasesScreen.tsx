import type { FormEvent } from "react";
import { Link } from "../../app/Link";
import { navigate } from "../../app/usePath";
import { formatFacts, t } from "../../i18n";
import { request } from "../../net/api";
import { explain, isRefusal } from "../lobby/lobby";
import { PageHeading } from "../lobby/PageHeading";
import { useAction } from "../lobby/useAction";
import { CASES, type CaseSummary, casePage, FIND, moment } from "./moderation";
import { useLoaded } from "./useLoaded";

const REFUSALS = { not_found: t("admin.thereIsNoSuchPlayerOr") };

/** The accounts about which something waits for a moderator, and a search for others. */
export function CasesScreen() {
  const { data, error, reload } = useLoaded<{ cases: CaseSummary[] }>(CASES);
  return (
    <>
      <PageHeading>{t("admin.cases")}</PageHeading>
      <p className="hint">{t("admin.playersOfAMatchThatYou")}</p>
      <Find />
      {!data && error === undefined && <p role="status">{t("admin.loadingTheCases")}</p>}
      {error !== undefined && <p role="alert">{problemText(error)}</p>}
      {data && (
        <section aria-labelledby="waiting">
          <h3 id="waiting">{t("admin.waitingForADecision")}</h3>
          {data.cases.length === 0 && <p>{t("admin.nothingIsWaiting")}</p>}
          <ul className="matches">
            {data.cases.map((one) => (
              <li key={one.account}>
                <div>
                  <strong>{one.name ?? t("admin.playerWithoutAName")}</strong>
                  <p className="hint">{summary(one)}</p>
                </div>
                <Link
                  to={casePage(one.account)}
                  className="button quiet"
                  label={t("admin.openTheCase", {
                    name: one.name ?? t("admin.playerWithoutAName"),
                  })}
                >
                  {t("admin.openTheCase2")}
                </Link>
              </li>
            ))}
          </ul>
        </section>
      )}
      <button type="button" className="button quiet" onClick={reload}>
        {t("admin.lookAgain")}
      </button>
    </>
  );
}

export function problemText(error: unknown): string {
  return isRefusal(error) ? explain(error, REFUSALS) : t("admin.theGameServerCannotBeReached");
}

function summary({ reports, signals, weight, appeals, since }: CaseSummary): string {
  return formatFacts([
    appeals > 0 && t("admin.appeals", { count: appeals }),
    reports > 0 && t("admin.reports2", { count: reports }),
    signals > 0 && t("admin.ofWeight", { count: signals, weight }),
    t("admin.since", { since: moment(since) }),
  ]);
}

function Find() {
  const { busy, problem, run } = useAction(REFUSALS);
  function find(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const name = new FormData(event.currentTarget).get("name");
    run(async () => {
      const { account } = await request<{ account: string }>("POST", FIND, { name });
      navigate(casePage(account));
    });
  }
  return (
    <form onSubmit={find}>
      <label htmlFor="player">{t("admin.nameOfAPlayer")}</label>
      <div className="row">
        <input
          id="player"
          name="name"
          autoComplete="off"
          spellCheck={false}
          aria-describedby="find-problem"
        />
        <button type="submit" className="button" disabled={busy}>
          {t("admin.find")}
        </button>
      </div>
      <p id="find-problem" role="alert">
        {problem}
      </p>
    </form>
  );
}
