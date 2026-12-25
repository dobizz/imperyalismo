/** How the player's nation stands with another one, in words. */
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
    const score = points ? ` War points: ${points.own} to their ${points.other}.` : "";
    return { words: `You are at war.${score}`, threat: true };
  }
  const notice = obligations?.notices.find((one) => one.nation === nation);
  if (notice) {
    const who = notice.given ? "You have" : "They have";
    const words = `${who} given notice: war starts in ${timeTo(notice.startTick, minute)}.`;
    return { words, threat: true };
  }
  // A vassalage counts as a non-aggression pact, and markOf says more.
  const bound = bondWith(nation, vassals, own) !== undefined;
  const pact = pactName(obligations?.pacts.find((one) => one.nation === nation)?.kind ?? 0);
  const truce = warfare?.truces.find((one) => one.nation === nation);
  const words = [
    !bound && pact && `${pact}.`,
    truce && `Truce for another ${timeTo(truce.untilTick, minute)}.`,
  ].filter(Boolean);
  return words.length > 0 ? { words: words.join(" "), threat: false } : undefined;
}
