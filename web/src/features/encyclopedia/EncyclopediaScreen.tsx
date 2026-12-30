import { Link } from "../../app/Link";
import { navigate } from "../../app/usePath";
import { t } from "../../i18n";
import { Encyclopedia, useEncyclopedia } from "./Encyclopedia";
import { INDEX } from "./names";
import { OpenPageContext } from "./openPage";

const followLink = (path: string) => navigate(path);

/** The encyclopedia as a page of the game, where each of its pages has an address. */
export function EncyclopediaScreen({ path }: { path: string }) {
  const encyclopedia = useEncyclopedia();
  return (
    <OpenPageContext value={followLink}>
      {path !== INDEX && (
        <p>
          <Link to={INDEX}>{t("encyclopedia.allPagesAndSearch")}</Link>
        </p>
      )}
      <Encyclopedia path={path} {...encyclopedia} />
    </OpenPageContext>
  );
}
