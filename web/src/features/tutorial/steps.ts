/**
 * The steps of the tutorial, and how the guide knows from the player's own view and from the controls on the screen what
 * is done. It knows nothing else, so orders count whenever and however the player gave them.
 */

import { t } from "../../i18n";
import { Connection, SolvencyStage } from "../../net/gen/imperyalismo/v1/server_pb";
import type { View } from "../../net/view";

export const STEPS = [
  "welcome",
  "food",
  "trade",
  "sawmill",
  "soldiers",
  "attack",
  "governance",
  "reserve",
  "end",
] as const;
export type StepId = (typeof STEPS)[number];

/** The parts of the view that the guide looks at. */
export const PARTS = ["nation", "economy", "market", "standingOrders", "units"] as const;
export type Seen = Pick<View, (typeof PARTS)[number]>;

/** The steps that only tell something, so the player says when to go on. */
export const isTold = (step: StepId) =>
  step === "welcome" || step === "attack" || step === "governance";

/** What gives food. The farm comes first, because most land has a place for it. */
const FOOD = ["grain_farm", "pasture", "fishery"];
const SAWMILL = ["sawmill"];

const provincesOf = (view: Seen) => [...(view.economy?.provinces.values() ?? [])];
const queued = (view: Seen, buildings: readonly string[]) =>
  provincesOf(view).some(({ queue }) => queue.some((one) => buildings.includes(one.building)));

/** The steps whose order the view shows. What comes to an end, such as an offer, goes from the view again. */
export function ordered(view: Seen): StepId[] {
  const { economy, market, standingOrders, nation, units } = view;
  const provinces = provincesOf(view);
  const soldiers =
    provinces.some(({ recruitment }) => recruitment.length > 0) ||
    // Only the player's own units that fight have a full strength.
    [...units.values()].some((unit) => unit.owner === nation && unit.fullStrength !== undefined);
  const sawmill =
    queued(view, SAWMILL) ||
    provinces.some(({ buildings }) => buildings.some((one) => SAWMILL.includes(one.building)));
  const done: Partial<Record<StepId, boolean>> = {
    food: economy !== null && queued(view, FOOD),
    trade: market !== null && (market.ownOffers.size > 0 || market.cargo.size > 0),
    sawmill: sawmill || soldiers, // It is there for the soldiers.
    soldiers,
    reserve: (standingOrders?.reserves.length ?? 0) > 0,
  };
  return STEPS.filter((step) => done[step]);
}

/** The first step that is not done. The last one never is. */
export const currentStep = (done: ReadonlySet<StepId>): StepId =>
  STEPS.find((step) => !done.has(step)) ?? "end";

/** A control on the screen, as the player left it. */
export interface Control {
  readonly value: string;
  /** Open, pressed or chosen. */
  readonly on: boolean;
  /** It has the focus, so the player may still be typing. */
  readonly typing: boolean;
}

/** One thing to do in a step. */
export interface Move {
  readonly kind:
    | "panel"
    | "page"
    | "province"
    | "building"
    | "build"
    | "buy"
    | "good"
    | "quantity"
    | "price"
    | "post"
    | "unit"
    | "train"
    | "look"
    | "reserve"
    | "keep"
    | "set";
  /** The `data-guide` of the control. */
  readonly target: string;
  /** What to choose or type there: a key of the content, or a text. */
  readonly pick: string;
  readonly done: (control: Control) => boolean;
}

const never = () => false;
const panel = (name: string): Move => ({
  ...{ kind: "panel", target: `panel ${name}`, pick: name },
  done: ({ on }) => on,
});
const page = (name: string): Move => ({
  ...{ kind: "page", target: `page ${name}`, pick: name },
  done: ({ on }) => on,
});
const choose = (
  kind: "province" | "building" | "good" | "unit" | "reserve",
  pick: string,
  fits: (value: string) => boolean,
): Move => ({ kind, target: kind, pick, done: ({ value }) => fits(value) });
/** Another number is as good, once the player has gone on from it. */
const type = (kind: "quantity" | "price" | "keep", pick: string): Move => ({
  ...{ kind, target: kind, pick },
  done: ({ value, typing }) => value.trim() === pick || (Number(value) > 0 && !typing),
});
/** The button that sends the order. The view says when that is done. */
const send = (kind: "build" | "post" | "train" | "set"): Move => ({
  ...{ kind, target: kind, pick: "" },
  done: never,
});

/** The moves to build one of the buildings, the best one if there is a place for it. */
function build(view: Seen, buildings: readonly string[]): Move[] {
  for (const building of buildings) {
    const fit = provincesOf(view).filter(
      ({ freeSlots, canBuild }) =>
        freeSlots > 0 && canBuild.some((choice) => choice.building === building),
    );
    // The capital needs no transport.
    const best = fit.find(({ connection }) => connection === Connection.CAPITAL) ?? fit[0];
    if (best) {
      const keys = fit.map(({ province }) => province);
      return [
        panel(t("economy.economy")),
        page(t("economy.provinces")),
        choose("province", best.province, (value) => keys.includes(value)),
        choose("building", building, (value) => buildings.includes(value)),
        send("build"),
      ];
    }
  }
  return [];
}

/** What to do in a step, one after the other. Nothing if the step only tells something, or cannot be done now. */
export function movesOf(step: StepId, view: Seen): Move[] {
  const { economy, market, standingOrders } = view;
  switch (step) {
    case "food":
      return build(view, FOOD);
    case "trade":
      return market && economy?.finances.stage === SolvencyStage.SOLVENT
        ? [
            panel(t("market.market")),
            page(t("market.newOffer")),
            { kind: "buy", target: "buy", pick: "", done: ({ on }) => on },
            choose("good", "timber", (value) => value !== ""),
            type("quantity", "10"),
            type("price", "1"),
            send("post"),
          ]
        : [];
    case "sawmill":
      return build(view, SAWMILL);
    case "soldiers": {
      const units = (economy?.unitTerms ?? []).filter((one) => !one.locked).map((one) => one.unit);
      const pick = units.includes("archers") ? "archers" : units[0];
      return pick === undefined
        ? []
        : [
            panel(t("economy.economy")),
            page(t("economy.provinces")),
            choose("unit", pick, (value) => units.includes(value)),
            send("train"),
          ];
    }
    case "governance":
      return economy?.governance
        ? [
            panel(t("economy.economy")),
            page(t("economy.governance")),
            { kind: "look", target: "load", pick: "", done: never },
          ]
        : [];
    case "reserve":
      return standingOrders
        ? [
            panel(t("orders.standingOrders")),
            page(t("orders.reserves")),
            choose("reserve", "grain", (value) => value !== ""),
            type("keep", "500"),
            send("set"),
          ]
        : [];
    default:
      return [];
  }
}

/** The number of the first move that is not done. `find` returns nothing for a control that is not on the screen. */
export function nextMove(
  moves: readonly Move[],
  find: (target: string) => Control | undefined,
): number {
  const at = moves.findIndex((move) => {
    const control = find(move.target);
    return !control || !move.done(control);
  });
  return Math.max(at, 0);
}
