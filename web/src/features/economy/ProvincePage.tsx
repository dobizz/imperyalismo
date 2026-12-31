import { useSyncExternalStore } from "react";
import { compareTexts, t } from "../../i18n";
import type { ProvinceEconomy } from "../../net/gen/imperyalismo/v1/server_pb";
import type { MatchStore } from "../../net/matchStore";
import type { Economy } from "../../net/view";
import { RecruitmentSection } from "../military/RecruitmentSection";
import { SiegeSection } from "../military/SiegeSection";
import { formatMoney, formatShare } from "./amounts";
import { CapitalSection } from "./CapitalSection";
import { ConstructionSection } from "./ConstructionSection";
import { type Catalogue, listAmounts } from "./catalogue";
import { ProspectingSection } from "./ProspectingSection";
import { countBlocked } from "./shortages";
import { useCapitalMove } from "./useCapitalMove";
import type { Orders } from "./useOrders";
import { WorkersSection } from "./WorkersSection";
import {
  describeConnection,
  describeLimit,
  describeWork,
  isCutOff,
  isHeldUp,
  nameWithGood,
} from "./words";

/** What one province makes, who works there and what it builds. */
export function ProvincePage({
  economy,
  catalogue,
  orders,
  selected,
  select,
  store,
}: {
  economy: Economy;
  catalogue: Catalogue;
  orders: Orders;
  /** The key of a province. If the nation does not have it, the first one shows. */
  selected: string;
  select: (province: string) => void;
  store: MatchStore;
}) {
  const move = useCapitalMove(store, orders);
  const occupations = useSyncExternalStore(
    store.subscribe,
    () => store.getState().view?.occupations,
  );
  const provinces = [...economy.provinces.values()]
    .map((province) => ({ province, name: catalogue.province(province.province) }))
    .sort((a, b) => compareTexts(a.name, b.name));
  const shown = economy.provinces.get(selected) ?? provinces[0]?.province;
  if (!shown) {
    return <p>{t("economy.theNationHasNoProvinces")}</p>;
  }
  const key = shown.province;
  const occupation = occupations?.get(key);
  return (
    <>
      <div>
        <label htmlFor="economy-province">{t("economy.province")}</label>
        <select
          id="economy-province"
          data-guide="province"
          value={key}
          onChange={(event) => select(event.target.value)}
        >
          {provinces.map(({ province, name }) => {
            const blocked = countBlocked(province);
            return (
              <option key={province.province} value={province.province}>
                {blocked > 0 ? t("economy.heldUp", { name, blocked }) : name}
              </option>
            );
          })}
        </select>
      </div>
      <SiegeSection store={store} province={key} provinceName={catalogue.province} />
      <ProductionSection province={shown} catalogue={catalogue} />
      {/* What was typed for one province must not go to another. */}
      <ConstructionSection
        key={`queue ${key}`}
        province={shown}
        catalogue={catalogue}
        orders={orders}
      />
      <RecruitmentSection
        key={`recruits ${key}`}
        province={shown}
        terms={economy.unitTerms}
        catalogue={catalogue}
        orders={orders}
      />
      <ProspectingSection
        key={`survey ${key}`}
        province={shown}
        catalogue={catalogue}
        orders={orders}
      />
      <CapitalSection
        key={`capital ${key}`}
        province={shown}
        economy={economy}
        catalogue={catalogue}
        move={move}
        occupied={occupation?.occupying === false}
      />
      <WorkersSection
        key={`workers ${key}`}
        province={shown}
        catalogue={catalogue}
        orders={orders}
      />
    </>
  );
}

function ProductionSection({
  province,
  catalogue,
}: {
  province: ProvinceEconomy;
  catalogue: Catalogue;
}) {
  return (
    <section aria-label={t("economy.production")}>
      <h3>{t("economy.production")}</h3>
      <p className={isCutOff(province.connection) ? "blocked" : undefined}>
        {describeConnection(province.connection)}
      </p>
      {province.buildings.length === 0 && <p>{t("economy.thereAreNoBuildingsYet")}</p>}
      <ul className="entries">
        {province.buildings.map((building, i) => {
          const info = catalogue.info(building.building);
          return (
            // biome-ignore lint/suspicious/noArrayIndexKey: buildings have no other name than their place.
            <li key={i}>
              <strong>{nameWithGood(building, catalogue)}</strong>
              {building.made.length > 0 && (
                <p>
                  {t("economy.madeInTheLastMinuteOf", {
                    made: listAmounts(building.made, catalogue),
                    share: formatShare(building.share),
                  })}
                </p>
              )}
              <p className={isHeldUp(building) ? "blocked" : undefined}>
                {describeLimit(building, catalogue)}
              </p>
              {info && (
                <p className="hint">
                  {t("economy.upkeepAMinute", {
                    work: describeWork(info.work, building.good, catalogue),
                    upkeep: formatMoney(info.upkeep),
                  })}
                </p>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}
