import { Link } from "../../app/Link";
import { t } from "../../i18n";
import { PageHeading } from "../lobby/PageHeading";
import { PlayTutorial } from "./TutorialEntry";
import { OVER } from "./words";

/** What a player sees when the tutorial has ended by itself, however that came. */
export function TutorialOver() {
  return (
    <main className="shell stack">
      <PageHeading Level="h1">{OVER.title}</PageHeading>
      <p>{OVER.text}</p>
      <div className="row">
        <Link to="/lobby/new" className="button">
          {t("tutorial.createAMatch")}
        </Link>
        <PlayTutorial quiet text={OVER.again} />
      </div>
      <p>
        <Link to="/">{t("tutorial.allMatches")}</Link>
      </p>
    </main>
  );
}
