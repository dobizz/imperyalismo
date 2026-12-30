import { t } from "../../i18n";
import type { Polled } from "../lobby/usePolled";
import { SaleCard } from "./SaleCard";
import { isOnlyTried, type Store } from "./store";
import { useStore } from "./useStore";

/**
 * What a player has bought, for one whom a sanction keeps from the rest of the game. Without it they would be charged and have
 * no way to stop it. It shows nothing to a player who has bought nothing.
 */
export function OwnPurchases() {
  const { data, error, update } = useStore();
  return (
    <>
      {error !== undefined && <p role="alert">{t("store.yourPurchasesCouldNotBeLoaded")}</p>}
      {data && <Purchases sales={data.sales} onChange={update} />}
    </>
  );
}

export function Purchases({
  sales,
  onChange,
}: {
  sales: Store["sales"];
  onChange: Polled<Store>["update"];
}) {
  const shown = sales.filter((sale) => !isOnlyTried(sale));
  if (shown.length === 0) {
    return null;
  }
  return (
    <section aria-labelledby="purchases">
      <h3 id="purchases">{t("store.yourPurchasesAndSubscriptions")}</h3>
      <ul className="cards">
        {shown.map((sale) => (
          <SaleCard key={sale.id} sale={sale} onChange={onChange} />
        ))}
      </ul>
    </section>
  );
}
