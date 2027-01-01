import {
  type KeyboardEvent,
  useEffect,
  useId,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import type { EventBridge } from "../../game/bridge";

import {
  AwayImportance,
  type AwayLine,
  type AwayReport,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { MatchStore } from "../../net/matchStore";
import { useCatalogue } from "../economy/catalogue";
import { AboutNames } from "../encyclopedia/NameLink";
import { townsOf } from "../governance/model";
import { useNations } from "../lobby/useNations";
import { lookAt } from "../military/Events";
import type { Panels } from "../panel/usePanels";
import { type Target, targetOf } from "./target";
import {
  CONTINUE,
  describeAbsence,
  describeAge,
  describeLine,
  describeQuiet,
  describeRest,
  IMPORTANCE,
  TITLE,
} from "./words";

/** What happened before this visit: it opens by itself once, and then from the match bar. */
export function Report({
  store,
  bridge,
  panels,
}: {
  store: MatchStore;
  bridge: EventBridge;
  panels: Panels;
}) {
  const report = useSyncExternalStore(store.subscribe, () => store.getState().report);
  const [seen, setSeen] = useState<AwayReport | null>(null);
  const [open, setOpen] = useState(false);
  if (report !== seen) {
    setSeen(report);
    setOpen(report !== null && report.lines.length > 0 && !report.again);
  }
  if (!report) {
    return null;
  }
  if (report.lines.length === 0) {
    return <span role="status">{describeQuiet(report)}</span>;
  }
  const go = (target: Target) => {
    setOpen(false);
    if (target.panel === undefined) {
      lookAt(bridge, target.hex);
    } else {
      panels.show(target.panel);
    }
  };
  return (
    <>
      <button
        type="button"
        className="button quiet"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        {TITLE}
      </button>
      {open && <Dialog {...{ store, bridge, report, go }} close={() => setOpen(false)} />}
    </>
  );
}

/** It leaves the rest of the page alone, so that alerts still come and can be read. */
function Dialog({
  store,
  bridge,
  report,
  go,
  close,
}: {
  store: MatchStore;
  bridge: EventBridge;
  report: AwayReport;
  go: (target: Target) => void;
  close: () => void;
}) {
  const id = useId();
  const next = useRef<HTMLButtonElement>(null);
  const { catalogue } = useCatalogue();
  const { nationName } = useNations();
  useEffect(() => {
    const before = document.activeElement as HTMLElement | null;
    next.current?.focus({ preventScroll: true });
    bridge.emit("inputEnabled", false); // The map must not move while the player scrolls here.
    return () => {
      bridge.emit("inputEnabled", true);
      before?.focus();
    };
  }, [bridge]);
  const key = (event: KeyboardEvent) => {
    if (event.key === "Escape") {
      event.stopPropagation(); // A panel below stays open.
      close();
    }
  };
  const view = store.getState().view;
  const towns = view ? townsOf(view) : new Map<string, number>();
  const rest = describeRest(report);
  return (
    <div
      role="dialog"
      aria-labelledby={`${id}-title`}
      aria-describedby={`${id}-text`}
      className="report"
      onKeyDown={key}
    >
      <div className="ends">
        <h2 id={`${id}-title`}>{TITLE}</h2>
        <p id={`${id}-text`}>{describeAbsence(report)}</p>
      </div>
      <ul className="lines">
        {report.lines.map((line, i) => (
          <Line
            // biome-ignore lint/suspicious/noArrayIndexKey: a report never changes.
            key={i}
            {...{ line, report, go }}
            words={describeLine(line, { catalogue, nationName })}
            target={targetOf(line, towns)}
          />
        ))}
      </ul>
      <div className="ends">
        <p className="grow">{rest}</p>
        <button ref={next} type="button" className="button" onClick={close}>
          {CONTINUE}
        </button>
      </div>
    </div>
  );
}

function Line({
  line,
  report,
  words,
  target,
  go,
}: {
  line: AwayLine;
  report: AwayReport;
  words: string;
  target: Target | undefined;
  go: (target: Target) => void;
}) {
  const [mark, level] = IMPORTANCE[line.importance] ?? IMPORTANCE[0];
  return (
    <li data-level={AwayImportance[line.importance]}>
      <span className="mark" title={level} aria-hidden="true">
        {mark}
      </span>
      <span className="unseen">{level}: </span>
      {target ? (
        <button type="button" className="link grow" onClick={() => go(target)}>
          {words}
        </button>
      ) : (
        <span className="grow">{words}</span>
      )}
      {target && <AboutNames text={words} />}
      <small>{describeAge(line, report)}</small>
    </li>
  );
}
