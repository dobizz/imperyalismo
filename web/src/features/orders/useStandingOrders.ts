import { useState } from "react";
import type { StandingRule } from "../../net/gen/imperyalismo/v1/server_pb";
import type { Intention, MatchStore } from "../../net/matchStore";
import { useOrders } from "../economy/useOrders";
import type { PageOf } from "../panel/panels";
import { EMPTY_FORM, formOf, type RuleForm, type RuleKind } from "./rules";
import { describeOrdersProblem } from "./words";

/** What the player types for a reserve. */
export interface ReserveForm {
  /** Empty for money. */
  readonly good: string;
  readonly amount: string;
}

export const EMPTY_RESERVE: ReserveForm = { good: "", amount: "" };

/** What the player does with standing orders. It outlives the panel, so that closing that loses no draft. */
export function useStandingOrders(store: MatchStore) {
  const orders = useOrders(store);
  const [page, setPage] = useState<PageOf<"orders">>("rules");
  const [form, setForm] = useState(EMPTY_FORM);
  const [reserve, setReserve] = useState(EMPTY_RESERVE);
  const busy = new Set(
    [
      ...orders.pending("putRule"),
      ...orders.pending("moveRule"),
      ...orders.pending("removeRule"),
    ].map(({ rule }) => rule),
  );

  /** Sends an order, and says whether the server accepted it, once the view shows what it did. */
  const send = (intention: Intention) => orders.sendAndSee(intention, describeOrdersProblem);

  function write(next: RuleForm) {
    orders.forget();
    setForm(next);
    setPage("writeARule");
  }

  return {
    page,
    setPage,
    form,
    setForm,
    /** Opens the builder with something in it. */
    write,
    edit: (rule: StandingRule) => write(formOf(rule)),
    async save(kind: RuleKind) {
      const { rule, on } = form;
      if (await send({ case: "putRule", value: { rule, on, kind } })) {
        // The player may have typed meanwhile. That is then a rule of its own.
        setForm((now) => (now === form ? EMPTY_FORM : now));
        setPage((now) => (now === "writeARule" ? "rules" : now));
      }
    },
    turn: ({ rule, kind }: StandingRule, on: boolean) =>
      send({ case: "putRule", value: { rule, on, kind } }),
    move: (rule: number, position: number) => send({ case: "moveRule", value: { rule, position } }),
    remove: (rule: number) => send({ case: "removeRule", value: { rule } }),
    /** Whether the view does not show yet what the player did with a rule, or with a new one for 0. */
    isBusy: (rule: number) => busy.has(rule),
    reserve,
    setReserve,
    /** Sets the reserve that the player has typed. */
    async keep(good: string, amount: bigint) {
      if (await send({ case: "setReserve", value: { good, amount } })) {
        setReserve((now) => (now === reserve ? EMPTY_RESERVE : now));
      }
    },
    release: (good: string) => send({ case: "setReserve", value: { good, amount: 0n } }),
    /** The goods, or "" for money, of which the reserve is being changed. */
    keeping: orders.pending("setReserve").map(({ good }) => good),
    problem: orders.problem,
    forget: orders.forget,
  };
}

export type Orders = ReturnType<typeof useStandingOrders>;
