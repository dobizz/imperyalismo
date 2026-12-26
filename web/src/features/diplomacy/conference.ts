/** What a peace conference means for the player, worked out from what the server sent. It decides nothing. */
import { ResolutionKind } from "../../net/gen/imperyalismo/v1/congress_pb";
import type { ConferenceParty, PeaceConference } from "../../net/gen/imperyalismo/v1/server_pb";
import type { ConferenceData } from "./catalogue";
import type { PageProps } from "./shared";

/**
 * The points that a province costs the player's nation, as the server counts it: that of a demand that it has seen,
 * and otherwise from the public rules. Undefined until those have loaded.
 */
export function costOf(
  province: string,
  sent: ConferenceParty | undefined,
  data: ConferenceData | undefined,
  {
    own,
    occupations,
    congress,
    catalogue,
  }: Pick<PageProps, "own" | "occupations" | "congress" | "catalogue">,
): number | undefined {
  const known = sent?.provinces.find((one) => one.province === province);
  if (known || !data) {
    return known?.cost;
  }
  const { rules, isCapital, hadAtStart } = data;
  const cost = isCapital(province) ? rules.cost_capital : rules.cost_province;
  const claim = congress?.inForce;
  if (
    claim?.kind === ResolutionKind.CLAIM &&
    claim.proposer === own &&
    claim.province === province
  ) {
    const percent = catalogue.congress?.claim_percent ?? 100;
    return Math.ceil((cost * Math.min(percent, rules.cost_held_percent)) / 100);
  }
  const half = occupations.get(province)?.occupying || hadAtStart(own, province);
  return half ? Math.ceil((cost * rules.cost_held_percent) / 100) : cost;
}

/** The points that an amount of money costs. */
export const costOfMoney = (money: bigint, { rules }: ConferenceData) =>
  Math.ceil(Number(money) / rules.money_per_point);

/** What the nation that a conference is on would lose. */
export interface Loss {
  readonly provinces: readonly { readonly province: string; readonly to: string }[];
  readonly money: bigint;
}

export function lossOf({ parties }: PeaceConference, silent: boolean): Loss {
  return {
    provinces: parties.flatMap(({ nation, provinces }) =>
      provinces
        .filter(({ granted, grantedBySilence }) => (silent ? grantedBySilence : granted))
        .map(({ province }) => ({ province, to: nation })),
    ),
    money: silent
      ? 0n
      : parties.reduce((sum, { money, moneyGranted }) => sum + (moneyGranted ? money : 0n), 0n),
  };
}

/** Who would get a province that several demand, or undefined. */
export const winnerOf = (province: string, { parties }: PeaceConference) =>
  parties.find((party) => party.provinces.some((one) => one.province === province && one.granted))
    ?.nation;
