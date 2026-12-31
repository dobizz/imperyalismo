import { type FormEvent, useState } from "react";
import { t } from "../../i18n";
import { ApiError, request } from "../../net/api";

// The server decides. These texts only explain its answers.
const rules = t("account.n3To24LettersOrDigits");
const refusals = new Map([
  ["name_too_short", t("account.thatNameIsTooShort")],
  ["name_too_long", t("account.thatNameIsTooLong")],
  ["name_characters", t("account.thatNameHasACharacterThat")],
  ["name_blocked", t("account.thatNameIsNotAllowed")],
  ["name_taken", t("account.anotherPlayerHasThatNameOr")],
  ["not_signed_in", t("account.youAreNoLongerSignedIn")],
]);

/** Asks a new player for a name. */
export function NameForm({ onSaved }: { onSaved: () => Promise<void> }) {
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState("");

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const name = new FormData(event.currentTarget).get("name");
    setSaving(true);
    setProblem("");
    try {
      await request("PUT", "/api/account/name", { name });
      await onSaved();
    } catch (error) {
      const code = error instanceof ApiError ? error.code : "";
      setProblem(refusals.get(code) ?? t("account.theNameCouldNotBeSaved"));
    }
    setSaving(false);
  }

  return (
    <form onSubmit={save}>
      <h2>{t("account.chooseYourName")}</h2>
      <p>{t("account.otherPlayersSeeThisName")}</p>
      <label htmlFor="name">{t("account.name2")}</label>
      <input
        id="name"
        name="name"
        autoComplete="off"
        spellCheck={false}
        aria-describedby="name-rules name-problem"
        aria-invalid={problem !== ""}
      />
      <p id="name-rules" className="hint">
        {rules}
      </p>
      <p id="name-problem" role="alert">
        {problem}
      </p>
      <button type="submit" className="button" disabled={saving}>
        {t("account.saveName")}
      </button>
    </form>
  );
}
