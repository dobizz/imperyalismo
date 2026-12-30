import { Link } from "../../app/Link";
import { t } from "../../i18n";
import { STORE } from "./store";

/** Leads to the store after the server has refused something with this code because it is premium, and never otherwise. */
export function PremiumLink({ after }: { after: string }) {
  return after === "premium_required" ? (
    <p>
      <Link to={STORE}>{t("store.whatAFreeAndAPremium")}</Link>
    </p>
  ) : null;
}
