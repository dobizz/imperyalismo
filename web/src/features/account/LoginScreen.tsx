// The server accepts only these names, and Keycloak shows its own page for one it does not know.
const providers = [
  { hint: "google", name: "Google" },
  { hint: "microsoft", name: "Microsoft" },
  { hint: "apple", name: "Apple" },
];

// The reasons that the server gives after a login that did not work.
const reasons = new Map([
  ["failed", "Signing in did not work. Please try again."],
  ["cancelled", "Signing in was cancelled."],
  ["blocked", "This account cannot sign in."],
  ["unavailable", "The sign-in service cannot be reached. Please try again later."],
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
      <h2 id="sign-in">Sign in to play</h2>
      {reason && <p role="alert">{reason}</p>}
      <ul className="choices">
        {providers.map(({ hint, name }) => (
          <li key={hint}>
            <a className="button" href={loginAddress(hint)}>
              Continue with {name}
            </a>
          </li>
        ))}
        <li>
          <a className="button quiet" href={loginAddress()}>
            Other ways to sign in
          </a>
        </li>
      </ul>
    </section>
  );
}
