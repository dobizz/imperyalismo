import { type KeyboardEvent, useEffect, useId, useRef } from "react";
import type { EventBridge } from "../../game/bridge";
import { formatFacts, formatSigned, t } from "../../i18n";
import { PactKind } from "../../net/gen/imperyalismo/v1/server_pb";
import type { View } from "../../net/view";
import { keepFocus } from "../panel/keepFocus";
import { formatTicks } from "../technology/time";
import { noticeOwed, type WarNoticeTerms } from "../units/orders";
import type { WarCosts } from "./catalogue";

/**
 * Asks before the player's nation declares war: on whom, with what cause and at what cost, or until when a
 * truce forbids it. With a pact between the two it says that this only gives notice, and until when. The server decides whether it can be done.
 */
export function WarDialog({
  view,
  nation,
  nationName,
  costs,
  attacks,
  busy,
  problem,
  bridge,
  declare,
  close,
}: {
  view: View;
  /** The key of the other nation. */
  nation: string;
  nationName: (key: string) => string;
  /** Undefined until the catalogue has loaded. */
  costs: WarCosts | undefined;
  /** The player ordered an attack, which follows once there is war. */
  attacks: boolean;
  /** The declaration is on its way. */
  busy: boolean;
  problem: string;
  bridge: EventBridge;
  declare: () => void;
  close: () => void;
}) {
  const name = nationName(nation);
  const id = useId();
  const safe = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    const before = document.activeElement as HTMLElement | null;
    safe.current?.focus();
    bridge.emit("inputEnabled", false);
    return () => {
      bridge.emit("inputEnabled", true);
      before?.focus();
    };
  }, [bridge]);
  const until = view.warfare?.truces.find((truce) => truce.nation === nation)?.untilTick ?? 0;
  const truce = until > view.tick;
  const cause = view.warfare?.causes.includes(nation) ?? false;
  const given = view.obligations?.notices.find((one) => one.given && one.nation === nation);
  const notice = noticeOwed(view, nation);
  const protector = view.vassals.get(nation)?.overlord ?? "";
  const vassalage =
    protector === view.nation
      ? "vassal"
      : view.vassals.get(view.nation)?.overlord === nation
        ? "overlord"
        : undefined;

  const key = (event: KeyboardEvent<HTMLElement>) => {
    if (event.key === "Escape") {
      event.stopPropagation();
      close();
    } else {
      keepFocus(event);
    }
  };
  const settled = truce || given !== undefined;
  return (
    <div className="veil">
      <div
        role="alertdialog"
        aria-modal="true"
        aria-labelledby={`${id}-title`}
        aria-describedby={`${id}-text`}
        className="dialog stack"
        onKeyDown={key}
      >
        <h2 id={`${id}-title`}>
          {truce
            ? t("military.thereIsATruceWith", { name })
            : given
              ? t("military.youHaveGivenNoticeOfWar", { name })
              : notice
                ? t("military.giveNoticeOfWar", { name })
                : t("military.declareWarOn", { name })}
        </h2>
        <div id={`${id}-text`} className="stack">
          {truce ? (
            <p>
              {t("military.neitherOfYouCanDeclareWar", { time: formatTicks(until - view.tick) })}
            </p>
          ) : given ? (
            <p>
              {t("military.theWarStartsByItselfIn", {
                time: formatTicks(given.startTick - view.tick),
              })}
            </p>
          ) : (
            <>
              {attacks && <p>{t("military.yourNationIsAtPeaceWith", { name })}</p>}
              {notice && <Notice {...{ notice, costs, name, vassalage }} />}
              {protector && protector !== view.nation && (
                <p className="blocked">
                  {t("military.isTheVassalOfWhoIs", { name, protector: nationName(protector) })}
                </p>
              )}
              <p className={cause ? undefined : "blocked"}>
                {cause ? t("military.youHaveACauseForThis") : t("military.youHaveNoCauseForThis")}
                {notice && <> {t("military.whatCountsIsWhetherYouHave")}</>}
              </p>
              {costs && <Costs {...{ cause, costs, name }} />}
              <p>
                {formatFacts(
                  [
                    notice
                      ? t("military.onceThereIsWarTradeCloses", { name })
                      : t("military.tradeCloses", { name }),
                    costs && t("military.ifYouHaveAnyThatCosts", { costs: broken(costs) }),
                    t("military.onlyAPeaceThatBothSign"),
                  ],
                  " ",
                )}
              </p>
              {attacks && (
                <p>
                  {notice
                    ? t("military.theAttackDoesNotFollowBy")
                    : t("military.theAttackFollowsAsSoonAs")}
                </p>
              )}
            </>
          )}
        </div>
        {problem && <p role="alert">{problem}</p>}
        <div className="row">
          <button ref={safe} type="button" className="button quiet" onClick={close}>
            {settled ? t("military.close") : t("military.stayAtPeace")}
          </button>
          {!settled && (
            <button
              type="button"
              className="button danger"
              aria-disabled={busy}
              onClick={() => busy || declare()}
            >
              {notice
                ? busy
                  ? t("military.givingNotice")
                  : t("military.giveNotice")
                : busy
                  ? t("military.declaringWar")
                  : t("military.declareWar")}
            </button>
          )}
        </div>
      </div>
    </div>
  );
}

const broken = (costs: WarCosts) =>
  t("military.reputationAndRelation", {
    reputation: formatSigned(costs.reputationTreatyBroken),
    relation: formatSigned(costs.relationTreatyBroken),
  });

/** Why a declaration only gives notice. */
function reasonOf(kind: PactKind, vassalage: "vassal" | "overlord" | undefined, name: string) {
  if (vassalage) {
    return t(vassalage === "vassal" ? "military.isYourVassal" : "military.isYourOverlord", {
      name,
    });
  }
  switch (kind) {
    case PactKind.NON_AGGRESSION:
      return t("military.youHaveANonAggressionPact", { name });
    case PactKind.DEFENSIVE:
      return t("military.youHaveADefensivePact", { name });
    case PactKind.ALLIANCE:
      return t("military.youHaveAnAlliance", { name });
    default:
      return t("military.youLeftAPactWithA", { name });
  }
}

/** Says that a declaration only gives notice, why, and what it does at once. */
function Notice({
  notice: { kind, ticks },
  costs,
  name,
  vassalage,
}: {
  notice: WarNoticeTerms;
  costs: WarCosts | undefined;
  name: string;
  /** What the other nation is to the player's in a vassalage, if there is one. */
  vassalage: "vassal" | "overlord" | undefined;
}) {
  const breaks = vassalage || kind > PactKind.NON_AGGRESSION;
  return (
    <>
      <p>
        {reasonOf(kind, vassalage, name)}{" "}
        {t("military.soThisOnlyGivesNoticeThe", { time: formatTicks(ticks) })}
      </p>
      {kind === PactKind.NON_AGGRESSION && !breaks && (
        <p>{t("military.thePactEndsAtOnceWithout")}</p>
      )}
      {breaks && (
        <p className="blocked">
          {vassalage
            ? t("military.theNoticeEndsTheVassalage")
            : t("military.theNoticeBreaksThatTreaty")}
          {costs && <> {t("military.whichCosts", { costs: broken(costs) })}</>}
        </p>
      )}
    </>
  );
}

function Costs({ cause, costs, name }: { cause: boolean; costs: WarCosts; name: string }) {
  return (
    <dl className="facts">
      <dt>{t("military.relationWith", { name })}</dt>
      <dd>{formatSigned(cause ? costs.relation : costs.relationNoCause)}</dd>
      {!cause && (
        <>
          <dt>{t("military.yourReputation")}</dt>
          <dd>{formatSigned(costs.reputationNoCause)}</dd>
          <dt>{t("military.unrestInYourProvinces")}</dt>
          <dd>{formatSigned(costs.unrestNoCause)}</dd>
        </>
      )}
    </dl>
  );
}
