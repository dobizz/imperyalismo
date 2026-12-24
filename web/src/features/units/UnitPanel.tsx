import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import type { EventBridge, GameEvents } from "../../game/bridge";
import { choose, parts, previewWays, prune, routesOf } from "../../game/selection";
import { MAP_COLUMNS } from "../../game/worldMap";
import type { Intention, MatchStore } from "../../net/matchStore";
import { useMovement } from "./useMovement";
import { describeRefusal } from "./words";

/** What one order may name until the catalogue has loaded. The server has the last word. */
const UNITS_PER_ORDER = 400;

const NONE: ReadonlySet<bigint> = new Set();

/** Whether keys belong to a text field and not to the map. */
const typing = (target: EventTarget | null) =>
  target instanceof Element &&
  target.closest("input, textarea, select, [contenteditable]") !== null;

/**
 * Selects the player's units and gives them orders to move and stop. The map says what was clicked,
 * and draws what is selected and the ways. The server decides what happens.
 */
export function UnitPanel({ store, bridge }: { store: MatchStore; bridge: EventBridge }) {
  const view = useSyncExternalStore(store.subscribe, () => store.getState().view);
  const [picked, setPicked] = useState(NONE);
  /** The next click orders a move. */
  const [moving, setMoving] = useState(false);
  const [boxing, setBoxing] = useState(false);
  const [hovered, setHovered] = useState<number>();
  /** The hex that a tap has chosen and that waits to be confirmed. */
  const [chosen, setChosen] = useState<number>();
  const [problem, setProblem] = useState("");
  const groups = useRef(new Map<string, ReadonlySet<bigint>>());
  const enabled = useRef(true);
  /** A click on the map chooses a province for the governance page, and gives no order. */
  const picking = useRef(false);

  // Units that have gone drop out of the selection.
  const selected = useMemo(() => (view ? prune(picked, view) : NONE), [picked, view]);
  if (view && selected !== picked) {
    setPicked(selected);
  }
  const movement = useMovement(selected.size > 0);
  const target = chosen ?? hovered;

  const preview = useMemo(
    () =>
      view && movement && target !== undefined && selected.size > 0
        ? previewWays(view, selected, target, movement)
        : undefined,
    [view, movement, target, selected],
  );
  const routes = useMemo(() => (view ? routesOf(view, selected) : []), [view, selected]);

  const aim = () => {
    setMoving(false);
    setHovered(undefined);
    setChosen(undefined);
  };
  const clear = () => {
    setPicked(NONE);
    setProblem("");
    aim();
  };

  const send = async (order: (units: bigint[]) => Intention) => {
    setProblem("");
    const size = movement?.unitsPerOrder ?? UNITS_PER_ORDER;
    const outcomes = await Promise.all(
      parts([...selected], size).map((units) => store.send(order(units))),
    );
    setProblem(outcomes.map(describeRefusal).find((words) => words !== "") ?? "");
  };
  const move = (hex: number) => {
    aim();
    const column = hex % MAP_COLUMNS;
    const row = Math.floor(hex / MAP_COLUMNS);
    send((units) => ({ case: "moveUnits", value: { units, column, row } }));
  };
  const stop = () => {
    aim();
    send((units) => ({ case: "stopUnits", value: { units } }));
  };

  const clicked = ({ hex, own, second, add, touch }: GameEvents["hexClicked"]) => {
    if (picking.current && !second) {
      return;
    }
    if (selected.size > 0 && (second || moving)) {
      // A first tap only shows the way.
      if (touch && chosen !== hex) {
        setChosen(hex);
      } else {
        move(hex);
      }
    } else if (!second && (own.length > 0 || !add)) {
      setPicked(choose(selected, own, add));
      setProblem("");
      aim();
    }
  };
  const boxed = ({ ids, add }: GameEvents["unitsBoxed"]) => {
    setPicked(choose(selected, ids, add));
    setProblem("");
    setBoxing(false);
  };
  const hover = ({ hex, second }: GameEvents["hexHovered"]) =>
    setHovered(moving || second ? hex : undefined);

  const key = (event: KeyboardEvent) => {
    if (!enabled.current || typing(event.target) || event.altKey) {
      return;
    }
    const command = event.ctrlKey || event.metaKey;
    const digit = /^Digit([1-9])$/.exec(event.code)?.[1];
    if (digit) {
      if (command) {
        event.preventDefault(); // Or the browser changes its tab.
        groups.current.set(digit, selected);
      } else {
        const group = groups.current.get(digit);
        if (group && view) {
          setPicked(prune(group, view));
        }
      }
    } else if (event.key === "Escape") {
      if (moving) {
        aim();
      } else {
        clear();
      }
    } else if (event.code === "KeyX" && !command && selected.size > 0) {
      stop();
    }
  };

  // The listeners are added once and always call what belongs to the newest state.
  const latest = useRef({ clicked, boxed, hover, key });
  latest.current = { clicked, boxed, hover, key };
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    bridge.on("hexClicked", (data) => latest.current.clicked(data), signal);
    bridge.on("unitsBoxed", (data) => latest.current.boxed(data), signal);
    bridge.on("hexHovered", (data) => latest.current.hover(data), signal);
    bridge.on("inputEnabled", (on) => (enabled.current = on), signal);
    bridge.on("picking", (on) => (picking.current = on), signal);
    window.addEventListener("keydown", (event) => latest.current.key(event), { signal });
    return () => controller.abort();
  }, [bridge]);

  // A map that has just loaded has missed what was said before.
  useEffect(() => {
    const controller = new AbortController();
    const tell = () => {
      bridge.emit("selected", selected);
      bridge.emit("boxMode", boxing);
      bridge.emit("ways", { preview: preview?.ways ?? [], routes });
    };
    tell();
    bridge.on("ready", tell, controller.signal);
    return () => controller.abort();
  }, [bridge, selected, boxing, preview, routes]);

  if (!view) {
    return null;
  }
  return (
    <section className="units-bar" aria-label="Units">
      <button
        type="button"
        className="button quiet"
        aria-pressed={boxing}
        title="Or hold Shift and drag"
        onClick={() => setBoxing(!boxing)}
      >
        Select area
      </button>
      {selected.size > 0 && (
        <>
          <span role="status">
            {selected.size === 1 ? "1 unit selected" : `${selected.size} units selected`}
          </span>
          <button
            type="button"
            className="button quiet"
            aria-pressed={moving}
            title="Or click with the right mouse button"
            onClick={() => (moving ? aim() : setMoving(true))}
          >
            Move
          </button>
          <button type="button" className="button quiet" title="X" onClick={stop}>
            Stop
          </button>
          <button type="button" className="button quiet" title="Escape" onClick={clear}>
            Clear
          </button>
          {[...selected].some((id) => view.units.get(id)?.routed) && (
            <span role="status">A routed unit takes no orders until it has rallied.</span>
          )}
          {moving && <span>Choose where to go.</span>}
          {chosen !== undefined && (
            <button type="button" className="button" onClick={() => move(chosen)}>
              Go
            </button>
          )}
          {preview?.blocked && <span role="status">No known way there.</span>}
        </>
      )}
      {problem && <span role="alert">{problem}</span>}
    </section>
  );
}
