/** Vassals, overlords and annexed nations, in words. See "Vassals and annexation" in docs/design/gameplay.md. */
import type { Treaty, Vassal } from "../../net/gen/imperyalismo/v1/server_pb";
import { TreatySide, type TreatyTerm } from "../../net/gen/imperyalismo/v1/treaty_pb";
import type { View } from "../../net/view";
import type { PageProps } from "./shared";

export interface Bond {
  readonly vassal: Readonly<Vassal>;
  /** The player's nation is the overlord, and otherwise the vassal. */
  readonly rules: boolean;
}

/** The vassalage between the player's nation and another. */
export function bondWith(nation: string, vassals: View["vassals"], own: string): Bond | undefined {
  const [theirs, ours] = [vassals.get(nation), vassals.get(own)];
  if (theirs?.overlord === own) {
    return { vassal: theirs, rules: true };
  }
  return ours?.overlord === nation ? { vassal: ours, rules: false } : undefined;
}

/** What everybody knows of a nation: whose vassal or overlord it is, or what became of it. Empty for nothing. */
export function markOf(
  nation: string,
  { vassals, annexed, eliminated, own, nationName }: PageProps,
): string {
  const heir = annexed.get(nation)?.by;
  if (heir) {
    return heir === own ? "Part of your nation" : `Part of ${nationName(heir)}`;
  }
  if (eliminated.has(nation)) {
    return "Has lost the game";
  }
  const overlord = vassals.get(nation)?.overlord;
  if (overlord) {
    return overlord === own ? "Your vassal" : `Vassal of ${nationName(overlord)}`;
  }
  const names = [...vassals.values()]
    .filter((one) => one.overlord === nation)
    .map((one) => (one.nation === own ? "your nation" : nationName(one.nation)));
  return names.length > 0 ? `Overlord of ${names.join(", ")}` : "";
}

/** The side of the vassal, if the terms make one or end one. */
function submission(terms: readonly TreatyTerm[]) {
  for (const { term } of terms) {
    if (term.case === "vassalage" || term.case === "annexation") {
      return { kind: term.case, ours: term.value.vassal === TreatySide.SENDER };
    }
  }
  return undefined;
}

export const makesVassal = ({ clauses }: Treaty) =>
  submission(clauses.flatMap(({ term, done }) => (term && !done ? [term] : [])));

export interface Warning {
  readonly title: string;
  readonly yes: string;
  readonly no: string;
  readonly words: string;
}

/** What the player must understand before the own nation submits to another or ends, or undefined. */
export function warningOf(terms: readonly TreatyTerm[], name: string): Warning | undefined {
  const about = submission(terms);
  if (!about?.ours) {
    return undefined;
  }
  return about.kind === "annexation"
    ? {
        title: `End your nation and give all of it to ${name}?`,
        yes: "Yes, end my nation",
        no: "No, keep my nation",
        words: `Your nation ends. All its provinces, goods, money and units go to ${name}, at once when both have signed. Nothing brings them back.`,
      }
    : {
        title: `Become the vassal of ${name}?`,
        yes: "Yes, become their vassal",
        no: "No, stay free",
        words: `Your nation becomes the vassal of ${name}, without an end date. You pay them tribute every hour. You can no longer declare war on others, or sign defensive pacts or alliances, and those that you have with others end. Breaking away later counts as a broken treaty.`,
      };
}

/** What the heir of a nation cannot see before it signs. Empty if the terms annex nobody else. */
export function hiddenDebts(terms: readonly TreatyTerm[], name: string): string {
  const about = submission(terms);
  return about?.kind === "annexation" && !about.ours
    ? `The debts of ${name} become yours too. You cannot see how large they are, so ask first.`
    : "";
}
