import type { ReactNode } from "react";
import type { Unit, View } from "../../net/view";
import { formatAmount, formatShare } from "../economy/amounts";
import { type Catalogue, joined } from "../economy/catalogue";
import { atWar, foreignAt } from "./orders";
import { describeOrder, describeQuarters, describeStance, describeSupply } from "./words";

/** How the selected units are: each fact of a single one, and a summary by type of several. */
export function UnitDetails({
  view,
  selected,
  catalogue,
}: {
  view: View;
  selected: ReadonlySet<bigint>;
  catalogue: Catalogue;
}) {
  const units = [...selected].map((id) => view.units.get(id)).filter((unit) => unit !== undefined);
  const [first] = units;
  return units.length === 1 ? (
    <OneUnit view={view} unit={first as Unit} catalogue={catalogue} />
  ) : (
    <ManyUnits units={units} catalogue={catalogue} />
  );
}

/** The names of what a type uses besides food. */
const goodsOf = (type: string, { military, good }: Catalogue) =>
  joined(
    (military.units.get(type)?.supplies ?? []).map((supply) => good(supply.good).toLowerCase()),
  );

const strengthOf = ({ strength = 0, fullStrength = strength }: Unit) =>
  `${formatAmount(BigInt(strength))} of ${formatAmount(BigInt(fullStrength))}`;

function OneUnit({ view, unit, catalogue }: { view: View; unit: Unit; catalogue: Catalogue }) {
  const { id, type, strength, morale, stance, supply, lacksGoods, aboard, routed } = unit;
  const places = catalogue.military.carries.get(type);
  const passengers = [...view.units.values()].filter((other) => other.aboard === id);
  const ship = aboard === undefined ? undefined : view.units.get(aboard);
  return (
    <dl className="unit">
      <Fact name="Unit">{catalogue.knowledge.unit(type)}</Fact>
      {strength !== undefined && (
        <>
          <Fact name="Strength">{strengthOf(unit)}</Fact>
          <Fact name="Morale">{formatShare(morale ?? 0)}</Fact>
          <Fact name="Supply" bad={supply !== undefined || lacksGoods}>
            {describeSupply(unit, goodsOf(type, catalogue))}
          </Fact>
        </>
      )}
      <Fact name="Order" bad={routed}>
        {describeOrder(unit)}
        {ship && `: ${catalogue.knowledge.unit(ship.type)}`}
      </Fact>
      {aboard === undefined && <Fact name="Stance">{describeStance(stance)}</Fact>}
      {places !== undefined && (
        <Fact name="Aboard">
          {passengers.length} of {places}
          {passengers.length > 0 &&
            `: ${joined(passengers.map((other) => catalogue.knowledge.unit(other.type)))}`}
        </Fact>
      )}
    </dl>
  );
}

function Fact({
  name,
  bad = false,
  children,
}: {
  name: string;
  bad?: boolean | undefined;
  children: ReactNode;
}) {
  return (
    <div className="fact">
      <dt>{name}</dt>
      <dd className={bad ? "blocked" : undefined}>{children}</dd>
    </div>
  );
}

function ManyUnits({ units, catalogue }: { units: readonly Unit[]; catalogue: Catalogue }) {
  const types = Map.groupBy(units, ({ type }) => type);
  return (
    <ul className="summary" aria-label="Selected units">
      {[...types].map(([type, group]) => {
        const sum = (value: (unit: Unit) => number | undefined) =>
          group.reduce((total, unit) => total + (value(unit) ?? 0), 0);
        const fighters = group.filter(({ strength }) => strength !== undefined);
        const strength = sum((unit) => unit.strength);
        const troubles = [
          [group.filter(({ routed }) => routed).length, "routed"],
          [group.filter(({ supply }) => supply).length, "short of food"],
          [
            group.filter(({ lacksGoods }) => lacksGoods).length,
            `without ${goodsOf(type, catalogue) || "supplies"}`,
          ],
          [group.filter(({ aboard }) => aboard !== undefined).length, "aboard"],
        ] as const;
        const words = troubles.flatMap(([count, what]) => (count > 0 ? `${count} ${what}` : []));
        return (
          <li key={type}>
            <strong>
              {group.length} × {catalogue.knowledge.unit(type)}
            </strong>
            {fighters.length > 0 && (
              <>
                {" "}
                {strengthOf({
                  ...(group[0] as Unit),
                  strength,
                  fullStrength: sum((unit) => unit.fullStrength ?? unit.strength),
                })}{" "}
                strength, {formatShare(Math.round(sum((unit) => unit.morale) / fighters.length))}{" "}
                morale
              </>
            )}
            {words.length > 0 && <span className="blocked"> ({joined(words)})</span>}
          </li>
        );
      })}
    </ul>
  );
}

/** What the player sees on a hex of others: who holds it, and units by how much of them is left. */
export function ForeignHex({
  view,
  hex,
  owner,
  occupier,
  province,
  catalogue,
  nationName,
  declare,
}: {
  view: View;
  hex: number;
  /** The keys of who owns the hex and who occupies its town, or empty. */
  owner: string;
  occupier: string;
  province: string;
  catalogue: Catalogue;
  nationName: (key: string) => string;
  declare: (nation: string) => void;
}) {
  const units = foreignAt(view, hex);
  const nations = [...new Set([owner, occupier, ...units.map((unit) => unit.owner)])].filter(
    (key) => key !== "" && key !== view.nation,
  );
  return (
    <div className="foreign">
      <p>
        <strong>{catalogue.province(province)}</strong>
        {owner && `, ${nationName(owner)}`}
        {occupier && `, occupied by ${nationName(occupier)}`}
      </p>
      {units.length > 0 && (
        <ul className="summary" aria-label="Foreign units">
          {units.map(({ id, owner, type, strength }) => (
            <li key={id}>
              {nationName(owner)}: {catalogue.knowledge.unit(type)}
              {strength !== undefined && `, ${describeQuarters(strength)}`}
            </li>
          ))}
        </ul>
      )}
      <div className="row">
        {nations.map((nation) =>
          atWar(view, nation) ? (
            <span key={nation} className="blocked">
              You are at war with {nationName(nation)}.
            </span>
          ) : (
            <button
              key={nation}
              type="button"
              className="button danger"
              onClick={() => declare(nation)}
            >
              Declare war on {nationName(nation)}…
            </button>
          ),
        )}
      </div>
    </div>
  );
}
