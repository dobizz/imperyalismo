import { type ReactNode, useState } from "react";
import { Link } from "../../app/Link";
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

const STANDINGS = { active: "Can play", suspended: "Suspended", banned: "Banned" };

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
      <p role="status">Loading the case…</p>
    ) : (
      <>
        <PageHeading>This case cannot be shown</PageHeading>
        <p role="alert">{problemText(error)}</p>
        <Link to={CASES_PAGE}>All cases</Link>
      </>
    );
  }
  return (
    <>
      <PageHeading>Case of {data.name ?? "a player without a name"}</PageHeading>
      <p>{`${STANDINGS[data.status] ?? data.status} · Account since ${moment(data.created_at)}`}</p>
      <Outcome text={outcome} />
      <p role="alert">
        {problem}
        {error !== undefined && ` What you see may be old. ${problemText(error)}`}
      </p>
      <Reports list={data.reports} busy={busy} decide={decide} />
      <Signals list={data.signals} busy={busy} decide={decide} />
      <Matches account={account} data={data} />
      <section aria-labelledby="sanctions">
        <h3 id="sanctions">Sanctions</h3>
        {data.sanctions.length === 0 && <p>None yet.</p>}
        <ul className="cards">
          {data.sanctions.map((one) => (
            <SanctionItem key={one.id} sanction={one} busy={busy} decide={decide} />
          ))}
        </ul>
        <SanctionForm
          busy={busy}
          onIssue={(sanction) => decide("sanctions", sanction, "The sanction is in force.")}
        />
      </section>
      <section aria-labelledby="history">
        <h3 id="history">History</h3>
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
        <Link to={CASES_PAGE}>All cases</Link>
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
      <h3 id="reports">Reports</h3>
      {list.length === 0 && <p>None.</p>}
      <ul className="cards">
        {list.map((one) => (
          <li key={one.id}>
            <Heading title={wordsFor(one.reason)} status={wordsFor(one.status)}>
              {`${moment(one.created_at)} · By ${one.reporter ?? "a player who is gone"} · ${matchName(one.match)}`}
            </Heading>
            {one.details && <p>{one.details}</p>}
            {one.status === "open" && one.own && <p className="hint">{REFUSALS.own_report}</p>}
            {one.status === "open" && !one.own && (
              <Choice
                about={`the report by ${one.reporter ?? "a player who is gone"}`}
                busy={busy}
                yes="Acted on"
                no="Dismiss"
                onChoose={(actioned) =>
                  decide(`reports/${one.id}/decision`, { actioned }, "The report is closed.")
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
      <h3 id="signals">Signals</h3>
      <p className="hint">
        The server noticed these on its own. They are hints and prove nothing. A higher weight means
        a stronger hint.
      </p>
      {list.length === 0 && <p>None.</p>}
      <ul className="cards">
        {list.map((one) => (
          <li key={one.id}>
            <Heading title={wordsFor(one.kind)} status={one.reviewed ? "Looked at" : "New"}>
              {`${moment(one.created_at)} · Weight ${one.weight} · ${matchName(one.match)}`}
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
            decide("signals/review", { signals: waiting }, "The signals are marked as looked at.")
          }
        >
          Mark all as looked at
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
      <h3 id="evidence">Evidence</h3>
      <ul className="cards">
        {[...matches.values()].map((match) => (
          <li key={match.id}>
            <h4>{match.name}</h4>
            <button
              type="button"
              className="button quiet"
              aria-expanded={open === match.id}
              aria-label={`${open === match.id ? "Hide" : "Show"} the evidence from ${match.name}`}
              onClick={() => setOpen(open === match.id ? undefined : match.id)}
            >
              {open === match.id ? "Hide" : "Show"} the evidence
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
      <Heading title={kind} status={one.in_force ? "In force" : "Over"}>
        {[moment(one.starts_at), lasts(one), `By ${one.issued_by ?? "a moderator who is gone"}`]
          .filter(Boolean)
          .join(" · ")}
      </Heading>
      <p>{one.reason}</p>
      {one.in_force && (
        <button
          type="button"
          className="button quiet"
          aria-label={`Lift the sanction: ${kind}`}
          disabled={busy}
          onClick={() => decide(`sanctions/${one.id}/lift`, {}, "The sanction is lifted.")}
        >
          Lift the sanction
        </button>
      )}
      {appeal && (
        <div className="notice">
          <Heading title="Appeal" status={wordsFor(appeal.status)}>
            {moment(appeal.created_at)}
          </Heading>
          <p>{appeal.text}</p>
          {appeal.status === "open" && one.own && <p className="hint">{REFUSALS.own_sanction}</p>}
          {appeal.status === "open" && !one.own && (
            <Choice
              about={`the appeal against: ${kind}`}
              busy={busy}
              yes="Grant and lift the sanction"
              no="Reject"
              onChoose={(granted) =>
                decide(`appeals/${appeal.id}/decision`, { granted }, "The appeal is decided.")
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
          aria-label={`${yes ? props.yes : props.no}: ${props.about}`}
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
  return match ? `In ${match.name}` : "The match is gone";
}
