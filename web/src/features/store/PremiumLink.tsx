import { Link } from "../../app/Link";
import { STORE } from "./store";

/** Leads to the store after the server has refused something with this code because it is premium, and never otherwise. */
export function PremiumLink({ after }: { after: string }) {
  return after === "premium_required" ? (
    <p>
      <Link to={STORE}>What a free and a premium account give</Link>
    </p>
  ) : null;
}
