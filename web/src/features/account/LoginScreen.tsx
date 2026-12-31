// The server accepts only these names, and Keycloak shows its own page for one it does not know.
import { t } from "../../i18n";

const providers = [
  { hint: "google", name: t("account.google") },
  { hint: "microsoft", name: t("account.microsoft") },
  { hint: "apple", name: t("account.apple") },
];

// The reasons that the server gives after a login that did not work.
const reasons = new Map([
  ["failed", t("account.signingInDidNotWorkPlease")],
  ["cancelled", t("account.signingInWasCancelled")],
  ["blocked", t("account.thisAccountCannotSignIn")],
  ["unavailable", t("account.theSignInServiceCannotBe")],
]);

/** Where a login starts. Afterwards the server returns the player to the current page. */
function loginAddress(provider?: string): string {
  const query = new URLSearchParams({ return_to: window.location.pathname });
  if (provider) {
    query.set("provider", provider);
  }
  return `/api/auth/login?${query}`;
}

export function LoginScreen() {
  const reason = reasons.get(new URLSearchParams(window.location.search).get("login") ?? "");
  return (
    <section aria-labelledby="sign-in">
      <h2 id="sign-in">{t("account.signInToPlay")}</h2>
      {reason && <p role="alert">{reason}</p>}
      <ul className="choices">
        {providers.map(({ hint, name }) => (
          <li key={hint}>
            <a className="button" href={loginAddress(hint)}>
              {t("account.continueWith", { name })}
            </a>
          </li>
        ))}
        <li>
          <a className="button quiet" href={loginAddress()}>
            {t("account.otherWaysToSignIn")}
          </a>
        </li>
      </ul>
    </section>
  );
}
