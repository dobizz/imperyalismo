import { t } from "../i18n";

/** The first link of a page, for those who go through it with the Tab key. Only they see it. */
export function SkipLink() {
  return (
    // biome-ignore lint/a11y/useValidAnchor: it leads to a place on the page, but an invitation can stand after the "#".
    <a
      className="skip"
      href="#content"
      onClick={(event) => {
        event.preventDefault(); // The address stays as it is.
        document.getElementById("content")?.focus();
      }}
    >
      {t("app.skipToTheContent")}
    </a>
  );
}
