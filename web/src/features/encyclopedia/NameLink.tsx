import { Link } from "../../app/Link";
import { t } from "../../i18n";
import { namesIn, type PageId, pagePath, partsOf } from "./names";
import { useOpenPage } from "./openPage";

/** The name of a good, nation, technology, event or topic, which opens its page. */
export function NameLink({ page, name, label }: { page: PageId; name: string; label?: string }) {
  const open = useOpenPage();
  return (
    <Link to={pagePath(page)} className="name" {...(label && { label })} open={open}>
      {name}
    </Link>
  );
}

/** A text whose marked names are links. The JSX runtime puts it in place of every text with a mark. */
export function NamedText({ text }: { text: string }) {
  return partsOf(text).map((part, i) =>
    // biome-ignore lint/suspicious/noArrayIndexKey: the parts of a sentence have only their place.
    typeof part === "string" ? part : <NameLink key={i} {...part} />,
  );
}

/**
 * Links to the pages of the names in a text that is itself a button or a choice, and so cannot hold them. It stands beside
 * the button or the list.
 */
export function AboutNames({ text }: { text: string }) {
  const names = namesIn(text);
  const [only] = names;
  if (!only) {
    return null;
  }
  return (
    <small className="about">
      {names.length === 1 ? (
        <NameLink
          page={only.page}
          name={t("encyclopedia.about2")}
          label={t("encyclopedia.about", { name: only.name })}
        />
      ) : (
        <>
          {t("encyclopedia.about2")}{" "}
          {names.map((name, i) => (
            <span key={name.page}>
              {i > 0 && ", "}
              <NameLink {...name} label={t("encyclopedia.about", { name: name.name })} />
            </span>
          ))}
        </>
      )}
    </small>
  );
}
