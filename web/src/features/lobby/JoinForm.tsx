import type { FormEvent } from "react";
import { navigate } from "../../app/usePath";
import { t } from "../../i18n";
import { joinWith } from "./invite";
import { matchPage } from "./lobby";
import { useAction } from "./useAction";

/** Joins a match with an invite link or code. */
export function JoinForm() {
  const { busy, problem, run } = useAction();
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const text = String(new FormData(event.currentTarget).get("invite"));
    run(async () => {
      navigate(matchPage(await joinWith(text)));
    });
  }
  return (
    <form onSubmit={submit}>
      <label htmlFor="invite">{t("lobby.inviteLinkOrCode")}</label>
      <div className="row">
        <input
          id="invite"
          name="invite"
          autoComplete="off"
          spellCheck={false}
          aria-describedby="invite-problem"
          aria-invalid={problem !== ""}
        />
        <button type="submit" className="button quiet" disabled={busy}>
          {t("lobby.joinWithInvite")}
        </button>
      </div>
      <p id="invite-problem" role="alert">
        {problem}
      </p>
    </form>
  );
}
