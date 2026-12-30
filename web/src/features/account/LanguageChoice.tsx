import { currentLanguage, setLanguage, t } from "../../i18n";
import { LANGUAGES } from "../../i18n/languages";

/** Chooses the language, if there is more than one. For players there is only English yet. */
export function LanguageChoice({ choose = setLanguage }: { choose?: (tag: string) => void }) {
  const languages = Object.entries(LANGUAGES);
  if (languages.length < 2) {
    return null;
  }
  return (
    <>
      <h3>{t("account.language")}</h3>
      <label htmlFor="language">{t("account.languageOfTheGame")}</label>
      <select
        id="language"
        aria-describedby="language-hint"
        value={currentLanguage()}
        onChange={(event) => choose(event.target.value)}
      >
        {languages.map(([tag, { name }]) => (
          <option key={tag} value={tag} lang={tag} translate="no">
            {name}
          </option>
        ))}
      </select>
      <p id="language-hint" className="hint">
        {t("account.thePageLoadsAgainInThat")}
      </p>
    </>
  );
}
