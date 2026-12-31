import { type FormEvent, useState } from "react";
import { Link } from "../../app/Link";
import { t } from "../../i18n";
import { ApiError, request } from "../../net/api";
import { OwnSanctions } from "../admin/OwnSanctions";
import { AGENTS } from "../agents/agents";
import { PageHeading } from "../lobby/PageHeading";
import { STORE } from "../store/store";
import { AlertsForm } from "./AlertsForm";
import { LanguageChoice } from "./LanguageChoice";
import type { User } from "./useSession";

/** What the server waits for, in every language. */
const WORD = "DELETE";

const refusals = new Map([
  ["not_confirmed", t("account.typeDeleteInCapitalLettersTo", { word: WORD })],
  ["not_signed_in", t("account.youAreNoLongerSignedIn")],
]);

interface Props {
  user: User;
  /** Receives the address that ends the login at the sign-in service. */
  onDeleted: (next: string) => void;
}

/** What the game knows about the player, and how to take it away. */
export function AccountScreen({ user, onDeleted }: Props) {
  return (
    <>
      <PageHeading>{t("account.yourAccount")}</PageHeading>
      <p>
        {user.display_name
          ? t("account.name", { name: user.display_name })
          : t("account.nameNotChosenYet")}
        <br />
        {user.email ? t("account.email", { email: user.email }) : t("account.emailNotKnown")}
      </p>
      <OwnSanctions all />
      <h3>{t("account.purchasesAndSubscription")}</h3>
      <p>
        <Link to={STORE}>{t("account.seeBuyOrCancelInThe")}</Link>
      </p>
      <h3>{t("agents.aiAgents")}</h3>
      <p>
        <Link to={AGENTS}>{t("agents.letAnAgentPlay")}</Link>
      </p>
      <LanguageChoice />
      <AlertsForm email={user.email} />
      <h3>{t("account.yourData")}</h3>
      <p>{t("account.getEverythingTheGameStoresAbout")}</p>
      <a className="button quiet" href="/api/account/export" download>
        {t("account.downloadMyData")}
      </a>
      <DeleteForm onDeleted={onDeleted} />
    </>
  );
}

function DeleteForm({ onDeleted }: Pick<Props, "onDeleted">) {
  const [deleting, setDeleting] = useState(false);
  const [problem, setProblem] = useState("");

  async function remove(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const confirm = new FormData(event.currentTarget).get("confirm");
    setDeleting(true);
    setProblem("");
    try {
      const { redirect } = await request<{ redirect: string }>("POST", "/api/account/delete", {
        confirm,
      });
      onDeleted(redirect);
    } catch (error) {
      const code = error instanceof ApiError ? error.code : "";
      setProblem(refusals.get(code) ?? t("account.theAccountCouldNotBeDeleted"));
      setDeleting(false);
    }
  }

  return (
    <form onSubmit={remove}>
      <h3>{t("account.deleteYourAccount")}</h3>
      <p id="delete-effects">{t("account.thisRemovesYourNameEmailLogin")}</p>
      <label htmlFor="confirm">{t("account.typeDeleteToConfirm", { word: WORD })}</label>
      <input
        id="confirm"
        name="confirm"
        autoComplete="off"
        spellCheck={false}
        aria-describedby="delete-effects delete-problem"
        aria-invalid={problem !== ""}
      />
      <p id="delete-problem" role="alert">
        {problem}
      </p>
      <button type="submit" className="button danger" disabled={deleting}>
        {t("account.deleteMyAccount")}
      </button>
    </form>
  );
}
