import { useState } from "react";
import { Link } from "../../app/Link";
import { navigate } from "../../app/usePath";
import { mapPage } from "../lobby/lobby";
import { useAction } from "../lobby/useAction";
import { endTutorial, startTutorial } from "./match";
import { isOffered, stopOffering } from "./progress";
import { OFFER, PLAY, TITLE } from "./words";

/** The button that starts the tutorial, or goes back to the one that goes on. */
export function PlayTutorial({ quiet = false, text = PLAY }: { quiet?: boolean; text?: string }) {
  const { busy, problem, run } = useAction();
  const play = () =>
    run(async () => {
      const { id } = await startTutorial();
      stopOffering();
      navigate(mapPage(id));
    });
  return (
    <>
      <button
        type="button"
        className={quiet ? "button quiet" : "button"}
        disabled={busy}
        onClick={play}
      >
        {text}
      </button>
      {problem && <span role="alert">{problem}</span>}
    </>
  );
}

/** The tutorial in the lobby: offered to a new player, a way back while it goes on, and otherwise a button. */
export function TutorialEntry({
  running,
  suspended = false,
  isNew,
  onEnd,
}: {
  /** The ID of the tutorial that goes on. */
  running: string | undefined;
  /** The game was updated since it began, so it stands still. */
  suspended?: boolean | undefined;
  /** The player has no match and never finished one. */
  isNew: boolean;
  /** Runs once the player has ended it. */
  onEnd: () => void;
}) {
  const [offered, setOffered] = useState(isOffered);
  const { busy, problem, run } = useAction();
  if (running) {
    const end = () =>
      run(async () => {
        await endTutorial(running);
        onEnd();
      });
    return (
      <section aria-labelledby="tutorial" className="notice stack">
        <h3 id="tutorial">{TITLE}</h3>
        <p>{suspended ? OFFER.suspended : OFFER.running}</p>
        <div className="row">
          <Link to={mapPage(running)} className="button">
            {OFFER.proceed}
          </Link>
          <button type="button" className="button quiet" disabled={busy} onClick={end}>
            {OFFER.end}
          </button>
        </div>
        {problem && <p role="alert">{problem}</p>}
      </section>
    );
  }
  if (!isNew || !offered) {
    return (
      <p>
        <PlayTutorial quiet />
      </p>
    );
  }
  const refuse = () => {
    stopOffering();
    setOffered(false);
  };
  return (
    <section aria-labelledby="tutorial" className="notice stack">
      <h3 id="tutorial">{OFFER.title}</h3>
      <p>{OFFER.text}</p>
      <div className="row">
        <PlayTutorial />
        <button type="button" className="button quiet" onClick={refuse}>
          {OFFER.later}
        </button>
      </div>
    </section>
  );
}
