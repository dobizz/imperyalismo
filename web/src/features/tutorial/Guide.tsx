import { useEffect, useId, useRef, useState } from "react";
import { navigate } from "../../app/usePath";
import { t } from "../../i18n";
import type { MatchStore } from "../../net/matchStore";
import { useCatalogue } from "../economy/catalogue";
import { useAction } from "../lobby/useAction";
import { useNations } from "../lobby/useNations";
import { useParts } from "../panel/useParts";
import { endTutorial } from "./match";
import { measureGuide } from "./measureGuide";
import type { Progress } from "./progress";
import {
  currentStep,
  isTold,
  type Move,
  movesOf,
  ordered,
  PARTS,
  STEPS,
  type StepId,
} from "./steps";
import { useTarget } from "./useTarget";
import { describeMove, GUIDE, type Names, OFFER, STEP_WORDS, TITLE } from "./words";

/** The button in the match bar that shows and hides the guide. */
export function GuideButton({ progress: { hidden, hide, button } }: { progress: Progress }) {
  return (
    <button
      type="button"
      ref={button}
      className="button quiet"
      aria-expanded={!hidden}
      onClick={() => hide(!hidden)}
    >
      {GUIDE}
    </button>
  );
}

/**
 * Leads a new player through a tutorial, one step at a time. It only watches: the player gives every order in the usual
 * panels, and what the view shows counts, also what was done early or while the guide was hidden.
 */
export function Guide({
  match,
  store,
  progress,
}: {
  match: string;
  store: MatchStore;
  progress: Progress;
}) {
  const view = useParts(store, PARTS);
  const { catalogue } = useCatalogue();
  const names: Names = { catalogue, ...useNations() };
  const { done, hidden, finish, hide, button } = progress;
  const step = currentStep(done);
  // The step that an order has just finished, of which there is something more to say.
  const [before, setBefore] = useState<StepId>();
  const heading = useRef<HTMLHeadingElement>(null);
  const id = useId();

  const fresh = view ? ordered(view).filter((one) => !done.has(one)) : [];
  useEffect(() => {
    if (fresh.length > 0) {
      setBefore(fresh.includes(step) ? step : undefined);
      finish(fresh);
    }
  });

  // biome-ignore lint/correctness/useExhaustiveDependencies: each step begins at its top.
  useEffect(() => {
    const guide = heading.current?.closest(".guide");
    if (guide) {
      guide.scrollTop = 0;
    }
  }, [step]);

  if (!view || hidden) {
    return null;
  }
  const words = STEP_WORDS[step];
  const moves = movesOf(step, view);
  const stuck = moves.length === 0 ? words.stuck : undefined;
  const goOn = () => {
    setBefore(undefined);
    finish([step]);
    heading.current?.focus(); // The button that was clicked may be gone.
  };
  return (
    <section className="guide" aria-labelledby={id} ref={measureGuide}>
      {/* Read out when the step changes, and never while only the numbers of the match do. */}
      <div role="status">
        {before && <p>{STEP_WORDS[before].after?.(names)}</p>}
        <h2 id={id} ref={heading} tabIndex={-1}>
          <small>
            {t("tutorial.stepOf", {
              title: TITLE,
              step: STEPS.indexOf(step) + 1,
              length: STEPS.length,
            })}
          </small>{" "}
          {words.title}
        </h2>
      </div>
      {/* Before the reasons, so that it is in sight on a small screen as well. */}
      {stuck && <p className="blocked">{stuck}</p>}
      {moves.length > 0 && <Next key={step} {...{ store, moves, names }} />}
      {words.why(names, view).map((text, i) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: the paragraphs of a step stay in their order.
        <p key={`${step} ${i}`}>{text}</p>
      ))}
      <div className="row">
        {isTold(step) && (
          <button type="button" className="button" onClick={goOn}>
            {t("tutorial.goOn")}
          </button>
        )}
        {step === "end" && <End match={match} />}
        {!isTold(step) && step !== "end" && (
          <button type="button" className="button quiet" onClick={goOn}>
            {t("tutorial.skipThisStep")}
          </button>
        )}
        <button
          type="button"
          className="button quiet"
          onClick={() => {
            hide(true);
            button.current?.focus();
          }}
        >
          {t("tutorial.hideTheGuide")}
        </button>
      </div>
    </section>
  );
}

/** What to do next, and the way there. */
function Next({
  store,
  moves,
  names,
}: {
  store: MatchStore;
  moves: readonly Move[];
  names: Names;
}) {
  const { at, lead } = useTarget(store, moves);
  const move = moves[at] ?? moves[0];
  return (
    <div className="next">
      <p role="status">{move && describeMove(move, names)}</p>
      <button type="button" className="button quiet" onClick={lead}>
        {t("tutorial.takeMeThere")}
      </button>
    </div>
  );
}

/** The ways out at the end. */
function End({ match }: { match: string }) {
  const { busy, problem, run } = useAction();
  const go = (to: string) =>
    run(async () => {
      await endTutorial(match);
      navigate(to);
    });
  return (
    <>
      <button type="button" className="button" disabled={busy} onClick={() => go("/lobby/new")}>
        {t("tutorial.endItAndCreateAMatch")}
      </button>
      <button type="button" className="button quiet" disabled={busy} onClick={() => go("/")}>
        {OFFER.end}
      </button>
      {problem && <p role="alert">{problem}</p>}
    </>
  );
}
