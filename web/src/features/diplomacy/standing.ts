/** How the player's nation stands with another one, in words. */

import { formatFacts, t } from "../../i18n";
import type { Relation } from "../../net/gen/imperyalismo/v1/server_pb";
import { atWar } from "../units/orders";
import { type PageProps, timeTo } from "./shared";
import { bondWith } from "./vassals";
import { pactName, relationWord, signed, withNumber } from "./words";

export const relationOf = ({ relation }: Relation, { catalogue }: PageProps) =>
  withNumber(relationWord(relation, catalogue.diplomacy), signed(relation));

export const isWarWith = (nation: string, { warfare, own }: PageProps) =>
  atWar({ warfare, nation: own }, nation);

/** War, truce, notice or pact with a nation, in a sentence. */
export function stateOf(
  nation: string,
  props: PageProps,
): { words: string; threat: boolean } | undefined {
  const { warfare, obligations, minute, vassals, own } = props;
  if (isWarWith(nation, props)) {
    const points = props.peaceTalks?.points.find((one) => one.nation === nation);
    const words = [
      t("diplomacy.youAreAtWar"),
      points && t("diplomacy.warPointsToTheir", { own: points.own, other: points.other }),
    ];
    return { words: formatFacts(words, " "), threat: true };
  }
  const notice = obligations?.notices.find((one) => one.nation === nation);
  if (notice) {
    const words = t(notice.given ? "diplomacy.youGaveNotice" : "diplomacy.theyGaveNotice", {
      time: timeTo(notice.startTick, minute),
    });
    return { words, threat: true };
  }
  // A vassalage counts as a non-aggression pact, and markOf says more.
  const bound = bondWith(nation, vassals, own) !== undefined;
  const pact = pactName(obligations?.pacts.find((one) => one.nation === nation)?.kind ?? 0);
  const truce = warfare?.truces.find((one) => one.nation === nation);
  const words = [
    !bound && pact && t("diplomacy.sentence", { words: pact }),
    truce && t("diplomacy.truceForAnother", { time: timeTo(truce.untilTick, minute) }),
  ].filter((one) => one !== false && one !== undefined && one !== "");
  return words.length > 0 ? { words: formatFacts(words, " "), threat: false } : undefined;
}
