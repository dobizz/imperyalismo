import { type ReactNode, useState } from "react";
import { Link } from "../../app/Link";
import { formatFacts, t } from "../../i18n";
import { request } from "../../net/api";
import { PageHeading } from "../lobby/PageHeading";
import { useAction } from "../lobby/useAction";
import { problemText } from "./CasesScreen";
import { EvidenceOf } from "./EvidenceOf";
import {
  CASES_PAGE,
  type Case,
  caseApi,
  facts,
  KINDS,
  lasts,
  type MatchRef,
  moment,
  REFUSALS,
  type Report,
  type Sanction,
  type Signal,
  wordsFor,
} from "./moderation";
import { Outcome } from "./Outcome";
import { SanctionForm } from "./SanctionForm";
import { useLoaded } from "./useLoaded";

const STANDINGS = {
  active: t("admin.canPlay"),
  suspended: t("admin.suspended"),
  banned: t("admin.banned"),
};

/** Sends a decision to an address below the case, and says what was done. Resolves to whether that worked. */
type Decide = (path: string, body: unknown, done: string) => Promise<boolean>;

/** Everything about one account that a moderator needs to decide. */
export function CaseScreen({ account }: { account: string }) {
  const { data, error, reload } = useLoaded<Case>(caseApi(account));
  const { busy, problem, run } = useAction(REFUSALS);
  const [outcome, setOutcome] = useState("");

  const decide: Decide = async (path, body, done) => {
    let worked = false;
    setOutcome("");
    await run(async () => {
      await request("POST", `${caseApi(account)}/${path}`, body);
      worked = true;
      setOutcome(done);
      await reload();
    });
    return worked;
  };

  if (!data) {
    return error === undefined ? (
      <p role="status">{t("admin.loadingTheCase")}</p>
    ) : (
      <>
        <PageHeading>{t("admin.thisCaseCannotBeShown")}</PageHeading>
        <p role="alert">{problemText(error)}</p>
        <Link to={CASES_PAGE}>{t("admin.allCases")}</Link>
      </>
    );
  }
  return (
    <>
      <PageHeading>
        {t("admin.caseOf", { name: data.name ?? t("admin.aPlayerWithoutAName") })}
      </PageHeading>
      <p>
        {t("admin.accountSince", {
          standing: STANDINGS[data.status] ?? data.status,
          since: moment(data.created_at),
        })}
      </p>
      <Outcome text={outcome} />
      <p role="alert">
        {formatFacts(
          [
            problem,
            error !== undefined && t("admin.whatYouSeeMayBeOld", { error: problemText(error) }),
          ],
          " ",
        )}
      </p>
      <Reports list={data.reports} busy={busy} decide={decide} />
      <Signals list={data.signals} busy={busy} decide={decide} />
      <Matches account={account} data={data} />
      <section aria-labelledby="sanctions">
        <h3 id="sanctions">{t("admin.sanctions")}</h3>
        {data.sanctions.length === 0 && <p>{t("admin.noneYet")}</p>}
        <ul className="cards">
          {data.sanctions.map((one) => (
            <SanctionItem key={one.id} sanction={one} busy={busy} decide={decide} />
          ))}
        </ul>
        <SanctionForm
          busy={busy}
          onIssue={(sanction) => decide("sanctions", sanction, t("admin.theSanctionIsInForce"))}
        />
      </section>
      <section aria-labelledby="history">
        <h3 id="history">{t("admin.history")}</h3>
        <ol className="timeline">
          {data.history.map((event, i) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: the lines have no state, and two can be alike.
            <li key={i}>
              <span className="hint">{moment(event.created_at)}</span> {event.actor ?? "–"}:{" "}
              {wordsFor(event.action)} <span className="hint">{facts(event.details)}</span>
            </li>
          ))}
        </ol>
      </section>
      <p>
        <Link to={CASES_PAGE}>{t("admin.allCases")}</Link>
      </p>
    </>
  );
}

interface ListProps<T> {
  list: T[];
  busy: boolean;
  decide: Decide;
}

function Reports({ list, busy, decide }: ListProps<Report>) {
  return (
    <section aria-labelledby="reports">
      <h3 id="reports">{t("admin.reports")}</h3>
      {list.length === 0 && <p>{t("admin.none")}</p>}
      <ul className="cards">
        {list.map((one) => (
          <li key={one.id}>
            <Heading title={wordsFor(one.reason)} status={wordsFor(one.status)}>
              {t("admin.by", {
                time: moment(one.created_at),
                reporter: one.reporter ?? t("admin.aPlayerWhoIsGone"),
                match: matchName(one.match),
              })}
            </Heading>
            {one.details && <p>{one.details}</p>}
            {one.status === "open" && one.own && <p className="hint">{REFUSALS.own_report}</p>}
            {one.status === "open" && !one.own && (
              <Choice
                about={t("admin.theReportBy", {
                  reporter: one.reporter ?? t("admin.aPlayerWhoIsGone"),
                })}
                busy={busy}
                yes={t("admin.actedOn")}
                no={t("admin.dismiss")}
                onChoose={(actioned) =>
                  decide(`reports/${one.id}/decision`, { actioned }, t("admin.theReportIsClosed"))
                }
              />
            )}
          </li>
        ))}
      </ul>
    </section>
  );
}

function Signals({ list, busy, decide }: ListProps<Signal>) {
  const waiting = list.filter((one) => !one.reviewed).map((one) => one.id);
  return (
    <section aria-labelledby="signals">
      <h3 id="signals">{t("admin.signals")}</h3>
      <p className="hint">{t("admin.theServerNoticedTheseOnIts")}</p>
      {list.length === 0 && <p>{t("admin.none")}</p>}
      <ul className="cards">
        {list.map((one) => (
          <li key={one.id}>
            <Heading
              title={wordsFor(one.kind)}
              status={one.reviewed ? t("admin.lookedAt") : t("admin.new")}
            >
              {t("admin.weight", {
                time: moment(one.created_at),
                weight: one.weight,
                match: matchName(one.match),
              })}
            </Heading>
            <p>{facts(one.evidence)}</p>
          </li>
        ))}
      </ul>
      {waiting.length > 0 && (
        <button
          type="button"
          className="button quiet"
          disabled={busy}
          onClick={() =>
            decide("signals/review", { signals: waiting }, t("admin.theSignalsAreMarkedAsLooked"))
          }
        >
          {t("admin.markAllAsLookedAt")}
        </button>
      )}
    </section>
  );
}

/** The matches that a report or a signal names. The evidence is loaded only when somebody asks for it. */
function Matches({ account, data }: { account: string; data: Case }) {
  const [open, setOpen] = useState<string>();
  const matches = new Map<string, MatchRef>();
  for (const { match } of [...data.reports, ...data.signals]) {
    if (match) {
      matches.set(match.id, match);
    }
  }
  if (matches.size === 0) {
    return null;
  }
  return (
    <section aria-labelledby="evidence">
      <h3 id="evidence">{t("admin.evidence")}</h3>
      <ul className="cards">
        {[...matches.values()].map((match) => (
          <li key={match.id}>
            <h4>{match.name}</h4>
            <button
              type="button"
              className="button quiet"
              aria-expanded={open === match.id}
              aria-label={
                open === match.id
                  ? t("admin.hideTheEvidenceFrom", { name: match.name })
                  : t("admin.showTheEvidenceFrom", { name: match.name })
              }
              onClick={() => setOpen(open === match.id ? undefined : match.id)}
            >
              {open === match.id ? t("admin.hideTheEvidence") : t("admin.showTheEvidence")}
            </button>
            {open === match.id && <EvidenceOf account={account} match={match} />}
          </li>
        ))}
      </ul>
    </section>
  );
}

function SanctionItem({
  sanction: one,
  busy,
  decide,
}: {
  sanction: Sanction;
  busy: boolean;
  decide: Decide;
}) {
  const { appeal } = one;
  const kind = KINDS[one.kind] ?? one.kind;
  return (
    <li>
      <Heading title={kind} status={one.in_force ? t("admin.inForce") : t("admin.over")}>
        {formatFacts([
          moment(one.starts_at),
          lasts(one),
          t("admin.by2", { moderator: one.issued_by ?? t("admin.aModeratorWhoIsGone") }),
        ])}
      </Heading>
      <p>{one.reason}</p>
      {one.in_force && (
        <button
          type="button"
          className="button quiet"
          aria-label={t("admin.liftTheSanction", { kind })}
          disabled={busy}
          onClick={() => decide(`sanctions/${one.id}/lift`, {}, t("admin.theSanctionIsLifted"))}
        >
          {t("admin.liftTheSanction2")}
        </button>
      )}
      {appeal && (
        <div className="notice">
          <Heading title={t("admin.appeal")} status={wordsFor(appeal.status)}>
            {moment(appeal.created_at)}
          </Heading>
          <p>{appeal.text}</p>
          {appeal.status === "open" && one.own && <p className="hint">{REFUSALS.own_sanction}</p>}
          {appeal.status === "open" && !one.own && (
            <Choice
              about={t("admin.theAppealAgainst", { kind })}
              busy={busy}
              yes={t("admin.grantAndLiftTheSanction")}
              no={t("admin.reject")}
              onChoose={(granted) =>
                decide(`appeals/${appeal.id}/decision`, { granted }, t("admin.theAppealIsDecided"))
              }
            />
          )}
        </div>
      )}
    </li>
  );
}

function Heading(props: { title: string; status: string; children: ReactNode }) {
  return (
    <>
      <h4>
        {props.title} <span className="hint">{props.status}</span>
      </h4>
      <p className="hint">{props.children}</p>
    </>
  );
}

function Choice(props: {
  about: string;
  busy: boolean;
  yes: string;
  no: string;
  onChoose: (yes: boolean) => void;
}) {
  return (
    <div className="row">
      {([true, false] as const).map((yes) => (
        <button
          key={String(yes)}
          type="button"
          className="button quiet"
          aria-label={t("admin.choiceAbout", {
            choice: yes ? props.yes : props.no,
            about: props.about,
          })}
          disabled={props.busy}
          onClick={() => props.onChoose(yes)}
        >
          {yes ? props.yes : props.no}
        </button>
      ))}
    </div>
  );
}

function matchName(match: MatchRef | null): string {
  return match ? t("admin.in", { name: match.name }) : t("admin.theMatchIsGone");
}
