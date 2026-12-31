# Identity: Google and Microsoft sign-in

Players sign in at Keycloak, which passes them on to Google or Microsoft. The game server knows only Keycloak. This page sets up a staging or production host, and works for local development too.

**State:** The code is ready and tested against a real Keycloak with made-up client IDs. Nobody has signed in through Google or Microsoft yet. The owner must do the steps below once on staging, then tick P1-07 in the [plan](../plan/phase-01-accounts-and-lobby.md).

In the examples the game is at `https://play.example` and Keycloak at `https://id.example`, with a realm called `imperyalismo`.

## 1. Prepare the realm

Never import `deploy/keycloak/realm-imperyalismo.json` on a public host. It has test players with known passwords, a known client secret, and accepts logins for any port of the player's own computer.

Create the realm on the Keycloak admin page instead:

1. Under **Realm settings > General**, set **Require SSL** to *External requests*.
2. Under **Realm settings > Login**, turn off **User registration**.
3. Create the client `imperyalismo-server` of type OpenID Connect, with **Client authentication** on and only **Standard flow** ticked.
4. Set its **Valid redirect URI** to `https://play.example/api/auth/callback` and its **Valid post logout redirect URI** to `https://play.example/`. Use no wildcards.
5. Under the client's **Advanced** settings, set **Proof Key for Code Exchange Code Challenge Method** to `S256`.
6. Copy the client secret into the game server's `OIDC_CLIENT_SECRET`. Set `OIDC_ISSUER` to `https://id.example/realms/imperyalismo` and `PUBLIC_URL` to `https://play.example`.

## 2. Register with Google

1. In the [Google Cloud console](https://console.cloud.google.com/), create a project for this host.
2. Fill in the consent screen: audience *External*, and only the scopes `openid`, `email` and `profile`.
3. Create an OAuth client of type *Web application*.
4. Add the redirect URI `https://id.example/realms/imperyalismo/broker/google/endpoint`.
5. Keep the client ID and secret for step 4. Publish the app when more than the listed test users should sign in.

## 3. Register with Microsoft

1. In the [Microsoft Entra admin center](https://entra.microsoft.com/), open **App registrations** and choose **New registration**.
2. Choose accounts in *any organizational directory and personal Microsoft accounts*.
3. Add the redirect URI `https://id.example/realms/imperyalismo/broker/microsoft/endpoint` of type *Web*.
4. Under **Certificates & secrets**, create a client secret. Copy its *value*, not its ID.
5. The secret expires. Put a reminder in a calendar two weeks before that date.

## 4. Turn them on

Pass the settings as environment variables from the host's secret store. Never write them to a file in the repository. `.env` is ignored by Git and is for local development only.

| Variable | Value |
| --- | --- |
| `OIDC_ISSUER` | `https://id.example/realms/imperyalismo` |
| `KEYCLOAK_ADMIN`, `KEYCLOAK_ADMIN_PASSWORD` | An administrator in Keycloak's `master` realm |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` | From step 2 |
| `MICROSOFT_CLIENT_ID`, `MICROSOFT_CLIENT_SECRET` | From step 3 |

Then run:

```sh
make identity
```

It prints `on` or `off` for each provider. Run it again after any change, for example with a new secret. It works on a running Keycloak and keeps settings made by hand.

A provider without variables is turned **off**, so always pass both providers. It is never deleted, because Keycloak would then forget which player belongs to which login. If only one of the two variables is set, the command stops and changes nothing.

With `MCP_URL` the same command also prepares the realm for the [agents of players](agents.md).

While a provider is off, its button in the game leads to Keycloak's own login page.

## 5. Check it

Do this on staging with one Google account, one personal Microsoft account and one Microsoft work account.

- [ ] The button leads straight to the provider, without a Keycloak page first.
- [ ] After signing in, the game asks for a name.
- [ ] Signing out and in again returns to the same player.
- [ ] Cancelling at the provider returns to a page where the player can try again.

## Good to know

- **Email:** Keycloak marks a Google address as verified. It does not trust one from Microsoft, because an administrator of a work directory can enter any address there. The game server drops unverified addresses, so most Microsoft players have no email in the game.
- **One person, two providers:** if the address already belongs to another login, Keycloak asks the player to prove that both are theirs. That needs either a sign-in with the first provider or an email server under **Realm settings > Email**.
- **First sign-in:** Keycloak shows its *Review profile* page if the provider gave no name or address.

## A player wants to be forgotten

Players delete their game account themselves on the **Account** page. Keycloak still has a user with their address and the link to Google or Microsoft. The game keeps no trace that would lead there, so the player must ask for this and name the address:

1. In the Keycloak admin page, open **Users** in the realm and search for the address.
2. Check with the player that it is theirs, for example by a message to that address.
3. Choose **Delete**.
