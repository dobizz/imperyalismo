import { formatFacts, t } from "../../i18n";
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
      <p role="status">{t("admin.loadingTheEvidence")}</p>
    ) : (
      <p role="alert">{problemText(error)}</p>
    );
  }
  return (
    <section aria-label={t("admin.evidenceFrom", { name: match.name })}>
      <p>
        {t("admin.matchTick", {
          status: data.match.status,
          tick: String(data.tick),
        })}{" "}
        {data.seat_no === null
          ? t("admin.thePlayerHasLeftIt")
          : t("admin.seat", {
              seat: data.seat_no,
              nation: data.nation ? nationName(data.nation) : t("admin.noNationYet"),
            })}
      </p>
      {data.log_gone && <p>{t("admin.theOrdersAndMessagesWereRemoved")}</p>}
      <ul>
        {data.commands.map((c) => (
          <li key={c.source}>
            {t("admin.ordersByFromTickTo", {
              count: c.count,
              source: c.source,
              from: String(c.first_tick),
              since: moment(c.first_at),
              to: String(c.last_tick),
              until: moment(c.last_at),
            })}
          </li>
        ))}
      </ul>
      {!data.log_gone && (
        <p className="hint">
          {t("admin.stateHashesWereRecordedAnOperator", { hashes: data.hashes })}{" "}
          <code>{`go run ./cmd/replay ${data.match.id}`}</code>
        </p>
      )}
      <h5>{t("admin.messagesOfThePlayer")}</h5>
      <p className="hint">{t("admin.thoseToEverybodyAndPrivateOnes")}</p>
      {data.chat.length === 0 && <p>{t("admin.none")}</p>}
      <ul className="timeline">
        {data.chat.map((line, i) => (
          // biome-ignore lint/suspicious/noArrayIndexKey: the list never changes, and two lines can be alike.
          <li key={i}>
            <span className="hint">
              {formatFacts([moment(line.sent_at), line.private && t("admin.private")])}
            </span>{" "}
            {line.text}
          </li>
        ))}
      </ul>
    </section>
  );
}
