import { Link } from "../../app/Link";
import { PageHeading } from "../lobby/PageHeading";
import { PlayTutorial } from "./TutorialEntry";
import { OVER } from "./words";

/** What a player sees when the tutorial has ended by itself, however that came. */
export function TutorialOver() {
  return (
    <main className="shell stack">
      <PageHeading>{OVER.title}</PageHeading>
      <p>{OVER.text}</p>
      <div className="row">
        <Link to="/lobby/new" className="button">
          Create a match
        </Link>
        <PlayTutorial quiet text={OVER.again} />
      </div>
      <p>
        <Link to="/">All matches</Link>
      </p>
    </main>
  );
}
