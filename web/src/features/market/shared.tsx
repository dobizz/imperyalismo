import { useEffect, useId, useRef } from "react";
import { t } from "../../i18n";
import type { Market } from "../../net/view";
import { formatMoney } from "../economy/amounts";
import type { Catalogue } from "../economy/catalogue";
import { AboutNames } from "../encyclopedia/NameLink";
import { formatMinutes } from "../technology/time";
import type { Trading } from "./useTrading";

/** The server runs 5 ticks a second. */
export const TICKS_PER_MINUTE = 300;

export function describeTime(minutes: number): string {
  if (minutes <= 1) {
    return t("market.withinAMinute");
  }
  return t("market.inTime", { time: formatMinutes(minutes) });
}

/** What every page of the market gets. */
export interface PageProps {
  market: Market;
  catalogue: Catalogue;
  nationName: (key: string) => string;
  /** The keys of all goods, by name. */
  goods: readonly string[];
  trading: Trading;
}

/** A heading that gets the focus when the button that had it has gone. */
export function useFallbackFocus() {
  const heading = useRef<HTMLHeadingElement>(null);
  const inside = useRef(false);
  useEffect(() => {
    // The button that led to this page may have gone with the page before.
    if (document.activeElement === document.body) {
      heading.current?.focus();
    }
  }, []);
  useEffect(() => {
    if (inside.current && document.activeElement === document.body) {
      inside.current = false;
      heading.current?.focus();
    }
  });
  return {
    heading,
    around: {
      onFocus: () => {
        inside.current = true;
      },
      onBlur: () => {
        inside.current = false;
      },
    },
  };
}

/** What the rules value a good at, for who knows no price of the market. It is the same in every match. */
export function ReferencePrice({ catalogue, good }: { catalogue: Catalogue; good: string }) {
  const price = catalogue.referencePrice(good);
  return price === undefined ? null : (
    <p>{t("market.theRulesValueAUnitAt", { price: formatMoney(price) })}</p>
  );
}

export function GoodSelect({
  goods,
  catalogue,
  good,
  setGood,
  none,
  guide,
}: {
  goods: readonly string[];
  catalogue: Catalogue;
  good: string;
  setGood: (good: string) => void;
  /** What it says when no good is chosen. Missing if one always is. */
  none?: string;
  /** How the guide of the tutorial finds it. */
  guide?: string;
}) {
  const id = useId();
  return (
    <div>
      <label htmlFor={id}>{t("market.good")}</label>
      <select
        id={id}
        data-guide={guide}
        required
        value={good}
        onChange={(event) => setGood(event.target.value)}
      >
        {none && <option value="">{none}</option>}
        {goods.map((key) => (
          <option key={key} value={key}>
            {catalogue.good(key)}
          </option>
        ))}
      </select>
      {good && <AboutNames text={catalogue.good(good)} />}
    </div>
  );
}
