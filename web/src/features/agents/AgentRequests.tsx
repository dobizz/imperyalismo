import { fromJson, type JsonValue } from "@bufbuild/protobuf";
import { useId } from "react";
import { t } from "../../i18n";
import { Rich } from "../../i18n/Rich";
import { PeaceConferenceSchema } from "../../net/gen/imperyalismo/v1/server_pb";
import { TreatyTermSchema } from "../../net/gen/imperyalismo/v1/treaty_pb";
import { moment } from "../admin/moderation";
import { lossOf } from "../diplomacy/conference";
import { Terms } from "../diplomacy/shared";
import type { Names } from "../diplomacy/words";
import { formatMoney } from "../economy/amounts";
import { useCatalogue } from "../economy/catalogue";
import { useNations } from "../lobby/useNations";
import type { AgentRequest } from "./agents";

interface Props {
  requests: AgentRequest[];
  busy: boolean;
  onAnswer: (request: AgentRequest, answer: "confirm" | "decline") => void;
}

/** What agents have asked for that gives land away. Nothing of it happens unless the player confirms it here. */
export function AgentRequests({ requests, busy, onAnswer }: Props) {
  const { catalogue } = useCatalogue();
  const { nationName } = useNations();
  return requests.map((request) => (
    <Entry key={request.id} {...{ request, busy, onAnswer, catalogue, nationName }} />
  ));
}

const sentences = {
  propose: "agents.wantsToPropose",
  counter: "agents.wantsToCounter",
  accept: "agents.wantsToAccept",
} as const;

function Entry({
  request,
  busy,
  onAnswer,
  ...names
}: Names & Omit<Props, "requests"> & { request: AgentRequest }) {
  const about = useId();
  const { shown, confirmed } = request;
  const client = <code translate="no">{request.client_id}</code>;
  return (
    <div className="notice stack">
      <p id={about}>
        <strong>
          {shown.kind === "conference" ? (
            <Rich text="agents.wantsPeace" values={{ client }} />
          ) : (
            <Rich
              text={sentences[shown.kind]}
              values={{ client, nation: names.nationName(shown.nation ?? "") }}
            />
          )}
        </strong>
      </p>
      {shown.conference ? (
        <Losses {...names} conference={shown.conference} />
      ) : (
        <Terms {...names} terms={(shown.terms ?? []).map((term) => read(TreatyTermSchema, term))} />
      )}
      <p>{confirmed ? t("agents.noResultYet") : t("agents.nothingHappensUnless")}</p>
      {!confirmed && (
        <p className="hint">{t("agents.answerBefore", { time: moment(request.expires_at) })}</p>
      )}
      <div className="row">
        <button
          type="button"
          className="button danger"
          aria-describedby={about}
          disabled={busy}
          onClick={() => onAnswer(request, "confirm")}
        >
          {t("agents.confirm")}
        </button>
        {!confirmed && (
          <button
            type="button"
            className="button quiet"
            aria-describedby={about}
            disabled={busy}
            onClick={() => onAnswer(request, "decline")}
          >
            {t("agents.decline")}
          </button>
        )}
      </div>
    </div>
  );
}

/** The server may be newer than this page. */
const read = <Schema extends Parameters<typeof fromJson>[0]>(schema: Schema, json: JsonValue) =>
  fromJson<Schema>(schema, json, { ignoreUnknownFields: true });

function Losses({ conference, catalogue, nationName }: Names & { conference: JsonValue }) {
  const { provinces, money } = lossOf(read(PeaceConferenceSchema, conference), false);
  return (
    <ul>
      {provinces.map(({ province, to }) => (
        <li key={province}>
          {t("agents.youLose", { province: catalogue.province(province), nation: nationName(to) })}
        </li>
      ))}
      {money > 0n && <li>{t("agents.youPay", { money: formatMoney(money) })}</li>}
      {provinces.length === 0 && money === 0n && <li>{t("agents.youLoseNothing")}</li>}
    </ul>
  );
}
