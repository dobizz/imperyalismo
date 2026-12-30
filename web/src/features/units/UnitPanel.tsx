import {
  type ReactNode,
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import type { EventBridge, GameEvents } from "../../game/bridge";
import type { Box } from "../../game/camera";
import { middleHex } from "../../game/middle";
import { choose, parts, previewWays, prune, routesOf } from "../../game/selection";
import { MAP_COLUMNS } from "../../game/worldMap";
import type { Intention, MatchStore } from "../../net/matchStore";
import type { View } from "../../net/view";
import { useCatalogue } from "../economy/catalogue";
import { AboutNames } from "../encyclopedia/NameLink";
import { lookAt } from "../military/Events";
import { WarDialog } from "../military/WarDialog";
import {
  armiesOf,
  atWar,
  choicesFor,
  foreignAt,
  intentionFor,
  type Mode,
  noticeOwed,
  offersFor,
  type Target,
  targetAt,
} from "./orders";
import { ForeignHex, UnitDetails } from "./UnitDetails";
import { describeRefusal, describeStance, STANCES } from "./words";

/** What one order may name until the catalogue has loaded. The server has the last word. */
const UNITS_PER_ORDER = 400;
const WAYPOINTS = 8;

const NONE: ReadonlySet<bigint> = new Set();

/** The orders that need a place, each with its key. The arrows, W, A, S and D move the map. */
const MODES: readonly { mode: Mode; name: string; key: string; ask: string; hint?: string }[] = [
  {
    ...{ mode: "move", name: "Move", key: "M", ask: "Choose where to go." },
    hint: "Or click with the right mouse button",
  },
  {
    ...{ mode: "attackMove", name: "Attack-move", key: "F", ask: "Choose where to go." },
    hint: "Go there and attack enemies on the way",
  },
  {
    ...{ mode: "attack", name: "Attack", key: "T", ask: "Choose a foreign unit." },
    hint: "Or click an enemy with the right mouse button",
  },
  { mode: "patrol", name: "Patrol", key: "P", ask: "Choose the hexes to patrol along, then Go." },
  { mode: "guard", name: "Guard", key: "G", ask: "Choose one of your units or a hex." },
  { mode: "embark", name: "Embark", key: "E", ask: "Choose one of your ships." },
  { mode: "disembark", name: "Disembark", key: "L", ask: "Choose a hex of land." },
];
/** The orders whose way ends where the player points. */
const WALKS: ReadonlySet<Mode> = new Set(["move", "attackMove", "attack", "guard"]);
/** In the order of STANCES. */
const STANCE_KEYS = ["H", "J", "K"] as const;

const within = (target: EventTarget | null, selector: string) =>
  target instanceof Element && target.closest(selector) !== null;
/** Whether keys belong to a text field and not to the map. */
const typing = (target: EventTarget | null) =>
  within(target, "input, textarea, select, [contenteditable]");

/** A war that the player is asked about, with the attack that needs it. */
interface AskedWar {
  readonly nation: string;
  readonly attack?: { readonly units: readonly bigint[]; readonly target: bigint };
}

/**
 * Selects the player's units, says how they are and gives them orders. The map says what was clicked, and
 * draws what is selected and the ways. The server decides what happens.
 */
export function UnitPanel({
  store,
  bridge,
  nationName,
}: {
  store: MatchStore;
  bridge: EventBridge;
  nationName: (key: string) => string;
}) {
  const view = useSyncExternalStore(store.subscribe, () => store.getState().view);
  const [picked, setPicked] = useState(NONE);
  /** What the next click on the map orders. */
  const [mode, setMode] = useState<Mode>();
  /** The waypoints of a patrol so far. */
  const [points, setPoints] = useState<readonly number[]>([]);
  const [boxing, setBoxing] = useState(false);
  const [hovered, setHovered] = useState<number>();
  /** What a tap or the list has chosen and waits to be confirmed. */
  const [chosen, setChosen] = useState<Target>();
  const [problem, setProblem] = useState("");
  const [disbanding, setDisbanding] = useState(false);
  /** A hex of others that the player asked about. */
  const [looked, setLooked] = useState<number>();
  const [war, setWar] = useState<AskedWar>();
  const [warProblem, setWarProblem] = useState("");
  const [declaring, setDeclaring] = useState(false);
  /** An attack that waits until its war is in the view. */
  const [waiting, setWaiting] = useState<AskedWar>();
  const groups = useRef(new Map<string, ReadonlySet<bigint>>());
  const enabled = useRef(true);
  /** A click on the map chooses a province for the governance page, and gives no order. */
  const picking = useRef(false);
  const areas = useRef<readonly Box[]>([]);

  // Units that have gone drop out of the selection.
  const selected = useMemo(() => (view ? prune(picked, view) : NONE), [picked, view]);
  if (view && selected !== picked) {
    setPicked(selected);
  }
  const { catalogue, failed, retry } = useCatalogue(selected.size > 0 || looked !== undefined);
  const { military } = catalogue;
  const { movement } = military;
  const offers = useMemo(
    () => (view && selected.size > 0 ? offersFor(view, selected, military) : undefined),
    [view, selected, military],
  );
  // An order that no longer fits, for example because the ship has sunk.
  if (mode && !offers?.modes.has(mode)) {
    setMode(undefined);
  }

  const goal = chosen?.hex ?? hovered;
  const preview = useMemo(() => {
    if (!view || !movement || goal === undefined || selected.size === 0) {
      return undefined;
    }
    return mode && !WALKS.has(mode) ? undefined : previewWays(view, selected, goal, movement);
  }, [view, movement, goal, selected, mode]);
  const patrol = useMemo(
    () => (mode === "patrol" ? [[...points, ...(goal === undefined ? [] : [goal])]] : []),
    [mode, points, goal],
  );
  const routes = useMemo(() => (view ? routesOf(view, selected) : []), [view, selected]);

  const aim = (next?: Mode) => {
    setMode(next);
    setPoints([]);
    setHovered(undefined);
    setChosen(undefined);
    setDisbanding(false);
  };
  const pick = (ids: ReadonlySet<bigint>) => {
    setPicked(ids);
    setProblem("");
    setLooked(undefined);
    aim();
  };

  const send = useCallback(
    async (
      ids: Iterable<bigint>,
      order: (units: bigint[]) => Intention,
      size = movement?.unitsPerOrder ?? UNITS_PER_ORDER,
    ) => {
      setProblem("");
      const intentions = parts([...ids], size).map(order);
      const outcomes = await Promise.all(
        intentions.map(async (one) => describeRefusal(one.case, await store.send(one))),
      );
      setProblem(outcomes.find((words) => words !== "") ?? "");
    },
    [store, movement],
  );
  const stop = () => {
    aim();
    send(selected, (units) => ({ case: "stopUnits", value: { units } }));
  };
  const setStance = (stance: (typeof STANCES)[number]) =>
    send(selected, (units) => ({ case: "setStance", value: { units, stance } }));
  const disband = (units: readonly bigint[]) => {
    setDisbanding(false);
    send(units, ([unit]) => ({ case: "disbandUnit", value: { unit: unit as bigint } }), 1);
  };
  const askWar = (asked: AskedWar) => {
    setWarProblem("");
    setWar(asked);
  };
  /** Gives the order, or asks first if it needs a war. */
  const give = (kind: Mode, target: Target) => {
    aim();
    const enemy = kind === "attack" ? view?.units.get(target.unit as bigint)?.owner : undefined;
    if (view && enemy !== undefined && !atWar(view, enemy)) {
      askWar({ nation: enemy, attack: { units: [...selected], target: target.unit as bigint } });
    } else {
      send(selected, (units) => intentionFor(kind, units, target, points));
    }
  };
  const addPoint = (hex: number) => {
    setChosen(undefined);
    if (points.length < (movement?.waypointsPerOrder ?? WAYPOINTS)) {
      setProblem("");
      setPoints([...points, hex]);
    } else {
      setProblem(`A patrol has at most ${points.length} waypoints.`);
    }
  };
  /** Goes on with what is chosen: the next waypoint of a patrol, or the order. */
  const go = () => {
    if (mode === "patrol" && chosen) {
      addPoint(chosen.hex);
    } else if (mode === "patrol" && points.length > 0) {
      give(mode, { hex: points[0] as number });
    } else if (mode && chosen) {
      give(mode, chosen);
    }
  };
  const chooseHex = (view: View, mode: Mode, hex: number, confirmed: boolean) => {
    const target = targetAt(view, selected, mode, hex, military.carries);
    if (typeof target === "string") {
      setProblem(target);
      return;
    }
    setProblem("");
    if (mode === "patrol") {
      addPoint(hex);
    } else if (confirmed || chosen?.hex === hex) {
      give(mode, target);
    } else {
      setChosen(target);
    }
  };
  const look = (hex: number | undefined) => {
    const { owner = "", occupier = "" } = place(hex) ?? {};
    const foreign = [owner, occupier].some((key) => key !== "" && key !== view?.nation);
    const units = view && hex !== undefined && foreignAt(view, hex).length > 0;
    setLooked(foreign || units ? hex : undefined);
  };
  const place = (hex: number | undefined) =>
    hex === undefined ? undefined : view?.hexes[Math.floor(hex / MAP_COLUMNS)]?.[hex % MAP_COLUMNS];

  const clicked = ({ hex, own, second, add, touch }: GameEvents["hexClicked"]) => {
    if (!view || (picking.current && !second)) {
      return;
    }
    if (second) {
      if (selected.size > 0) {
        const enemy = foreignAt(view, hex).find(({ owner }) => atWar(view, owner));
        const attack = enemy && offers?.modes.has("attack");
        give(attack ? "attack" : "move", attack ? { hex, unit: enemy.id } : { hex });
      }
    } else if (mode) {
      chooseHex(view, mode, hex, !touch); // A first tap only shows the way.
    } else if (own.length > 0 || !add) {
      pick(choose(selected, own, add));
      if (own.length === 0) {
        look(hex);
      }
    }
  };
  const boxed = ({ ids, add }: GameEvents["unitsBoxed"]) => {
    pick(choose(selected, ids, add));
    setBoxing(false);
  };
  const hover = ({ hex, second }: GameEvents["hexHovered"]) =>
    setHovered(mode || second ? hex : undefined);
  const nextArmy = () => {
    const armies = view ? armiesOf(view) : [];
    const at = armies.findIndex(({ units }) => units.some((id) => selected.has(id)));
    const next = armies[(at + 1) % armies.length];
    if (next) {
      pick(new Set(next.units));
      lookAt(bridge, next.hex);
    }
  };
  const lookHere = () => {
    pick(NONE);
    look(middleHex(areas.current));
  };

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
          pick(prune(group, view));
        }
      }
      return;
    }
    if (event.key === "Escape") {
      if (mode || disbanding) {
        aim();
      } else {
        pick(NONE);
      }
      return;
    }
    if (command) {
      return;
    }
    if (event.key === "Enter") {
      if (!within(event.target, "button, a, summary")) {
        go();
      }
      return;
    }
    const letter = /^Key([A-Z])$/.exec(event.code)?.[1];
    const wanted = MODES.find((one) => one.key === letter)?.mode;
    const stance = STANCES[STANCE_KEYS.indexOf(letter as (typeof STANCE_KEYS)[number])];
    if (letter === "N") {
      nextArmy();
    } else if (letter === "I") {
      lookHere();
    } else if (wanted && offers?.modes.has(wanted)) {
      aim(mode === wanted ? undefined : wanted);
    } else if (stance && offers?.stance) {
      setStance(stance);
    } else if (letter === "X" && offers?.stop) {
      stop();
    } else if (letter === "B" && offers && offers.disband.length > 0) {
      setDisbanding(true);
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
    bridge.on("view", (now) => (areas.current = now), signal);
    window.addEventListener("keydown", (event) => latest.current.key(event), { signal });
    return () => controller.abort();
  }, [bridge]);

  // A map that has just loaded has missed what was said before.
  useEffect(() => {
    const controller = new AbortController();
    const tell = () => {
      bridge.emit("selected", selected);
      bridge.emit("boxMode", boxing);
      bridge.emit("ways", { preview: preview?.ways ?? patrol, routes });
    };
    tell();
    bridge.on("ready", tell, controller.signal);
    return () => controller.abort();
  }, [bridge, selected, boxing, preview, patrol, routes]);

  // The attack that the player wanted, once its war has begun.
  useEffect(() => {
    if (view && waiting?.attack && atWar(view, waiting.nation)) {
      setWaiting(undefined);
      const { units, target } = waiting.attack;
      const left = units.filter((id) => view.units.has(id));
      if (view.units.has(target) && left.length > 0) {
        send(left, (units) => ({ case: "attackUnit", value: { units, target } }));
      }
    }
  }, [view, waiting, send]);
  const declare = async (asked: AskedWar) => {
    const notice = noticeOwed(view as View, asked.nation); // The dialog needs a view.
    setDeclaring(true);
    const outcome = await store.send({ case: "declareWar", value: { nation: asked.nation } });
    setDeclaring(false);
    const words = describeRefusal("declareWar", outcome);
    setWarProblem(words);
    if (!words) {
      setWar(undefined);
      // After a notice the war is hours away, and by then the player may want something else.
      setWaiting(notice ? undefined : asked.attack && asked);
    }
  };

  if (!view) {
    return null;
  }
  const active = MODES.find((one) => one.mode === mode);
  const stances = new Set([...selected].map((id) => view.units.get(id)?.stance));
  const names = {
    nation: nationName,
    unit: catalogue.knowledge.unit,
    province: catalogue.province,
  };
  const spot = place(looked);
  return (
    <section className="units-bar" aria-label="Units">
      <div className="commands">
        <button
          type="button"
          className="button quiet"
          aria-pressed={boxing}
          title="Or hold Shift and drag"
          onClick={() => setBoxing(!boxing)}
        >
          Select area
        </button>
        <Command name="Next army" keys="N" onClick={nextArmy} />
        <Command name="Look" keys="I" title="What is in the middle?" onClick={lookHere} />
        {selected.size > 0 && (
          <>
            <span role="status">
              {selected.size === 1 ? "1 unit selected" : `${selected.size} units selected`}
            </span>
            <Command name="Clear" keys="Escape" onClick={() => pick(NONE)}>
              Esc
            </Command>
          </>
        )}
      </div>
      {offers && (
        <>
          <UnitDetails view={view} selected={selected} catalogue={catalogue} />
          <div className="commands" role="toolbar" aria-label="Orders">
            {MODES.filter((one) => offers.modes.has(one.mode)).map(({ mode: one, ...rest }) => (
              <Command
                key={one}
                name={rest.name}
                keys={rest.key}
                title={rest.hint}
                pressed={mode === one}
                onClick={() => aim(mode === one ? undefined : one)}
              />
            ))}
            {offers.stop && <Command name="Stop" keys="X" onClick={stop} />}
            {offers.stance && (
              <fieldset className="commands">
                <legend className="unseen">Stance</legend>
                {STANCES.map((stance, i) => (
                  <Command
                    key={stance}
                    name={describeStance(stance)}
                    keys={STANCE_KEYS[i] as string}
                    pressed={stances.size === 1 && stances.has(stance)}
                    onClick={() => setStance(stance)}
                  />
                ))}
              </fieldset>
            )}
            {offers.disband.length > 0 && (
              <Command name="Disband" keys="B" danger onClick={() => setDisbanding(true)} />
            )}
          </div>
          {[...selected].some((id) => view.units.get(id)?.routed) && (
            <span role="status">A routed unit takes no orders until it has rallied.</span>
          )}
          {active && (
            <div className="commands">
              <span>{active.ask}</span>
              <Choices
                key={active.mode}
                choices={choicesFor(view, selected, active.mode, military.carries, names)}
                choose={(target) => {
                  setProblem("");
                  setChosen(target);
                }}
                middle={() => {
                  const hex = middleHex(areas.current);
                  if (hex !== undefined) {
                    const target = targetAt(view, selected, active.mode, hex, military.carries);
                    setProblem(typeof target === "string" ? target : "");
                    setChosen(typeof target === "string" ? undefined : target);
                  }
                }}
              />
              {active.mode === "patrol" && points.length > 0 && (
                <span role="status">
                  {points.length === 1 ? "1 waypoint" : `${points.length} waypoints`}
                </span>
              )}
              {(chosen || points.length > 0) && (
                <Command
                  name={active.mode === "patrol" && chosen ? "Add waypoint" : "Go"}
                  keys="Enter"
                  onClick={go}
                >
                  ↵
                </Command>
              )}
            </div>
          )}
          {preview?.blocked && <span role="status">No known way there.</span>}
          {disbanding && (
            <Disband
              count={offers.disband.length}
              disband={() => disband(offers.disband)}
              keep={() => aim()}
            />
          )}
        </>
      )}
      {looked !== undefined && spot && (
        <ForeignHex
          {...{ view, catalogue, nationName }}
          hex={looked}
          owner={spot.owner}
          occupier={spot.occupier}
          province={spot.province}
          declare={(nation) => askWar({ nation })}
        />
      )}
      {failed && (
        <span role="alert">
          The names of units could not be loaded.{" "}
          <button type="button" className="button quiet" onClick={retry}>
            Try again
          </button>
        </span>
      )}
      {problem && <span role="alert">{problem}</span>}
      {war && (
        <WarDialog
          {...{ view, bridge, nationName }}
          nation={war.nation}
          costs={military.war}
          attacks={war.attack !== undefined}
          busy={declaring}
          problem={warProblem}
          declare={() => declare(war)}
          close={() => setWar(undefined)}
        />
      )}
    </section>
  );
}

/** A button with the key that does the same. */
function Command({
  name,
  keys,
  title,
  pressed,
  danger = false,
  onClick,
  children = keys,
}: {
  name: string;
  /** The name of the key. */
  keys: string;
  title?: string | undefined;
  pressed?: boolean;
  danger?: boolean;
  onClick: () => void;
  /** What stands for the key on the button, if not its name. */
  children?: ReactNode;
}) {
  return (
    <button
      type="button"
      className={danger ? "button danger" : "button quiet"}
      aria-pressed={pressed}
      aria-keyshortcuts={keys}
      title={title}
      onClick={onClick}
    >
      {name}
      <span className="key" aria-hidden="true">
        {children}
      </span>
    </button>
  );
}

/** Chooses where an order goes without a pointer. */
function Choices({
  choices,
  choose,
  middle,
}: {
  choices: ReturnType<typeof choicesFor>;
  choose: (target: Target | undefined) => void;
  middle: () => void;
}) {
  const id = useId();
  const [value, setValue] = useState("");
  const keyOf = ({ hex, unit }: Target) => `${hex} ${unit ?? ""}`;
  return (
    <div className="where">
      <label htmlFor={id}>Or from a list</label>
      <select
        id={id}
        value={value}
        onChange={({ target }) => {
          setValue(target.value);
          if (target.value === "middle") {
            middle();
          } else {
            choose(choices.find((one) => keyOf(one.target) === target.value)?.target);
          }
        }}
      >
        <option value="">On the map</option>
        <option value="middle">The middle of the screen</option>
        {choices.map(({ target, name }) => (
          <option key={keyOf(target)} value={keyOf(target)}>
            {name}
          </option>
        ))}
      </select>
      <AboutNames text={choices.find((one) => keyOf(one.target) === value)?.name ?? ""} />
    </div>
  );
}

function Disband({
  count,
  disband,
  keep,
}: {
  count: number;
  disband: () => void;
  keep: () => void;
}) {
  const safe = useRef<HTMLButtonElement>(null);
  useEffect(() => safe.current?.focus(), []);
  const what = count === 1 ? "this unit" : `these ${count} units`;
  return (
    <fieldset className="notice stack">
      <legend>Disband {what} for good?</legend>
      <p>The people go back to work, and what {count === 1 ? "it" : "they"} cost is lost.</p>
      <div className="row">
        <button ref={safe} type="button" className="button quiet" onClick={keep}>
          Keep
        </button>
        <button type="button" className="button danger" onClick={disband}>
          Disband {what}
        </button>
      </div>
    </fieldset>
  );
}
