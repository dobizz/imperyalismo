import { useState } from "react";
import type { StandingRule } from "../../net/gen/imperyalismo/v1/server_pb";
import type { Intention, MatchStore } from "../../net/matchStore";
import { useOrders } from "../economy/useOrders";
import { EMPTY_FORM, formOf, type RuleForm, type RuleKind } from "./rules";
import { describeOrdersProblem } from "./words";

export const PAGES = ["Rules", "Write a rule", "Reserves"] as const;
export type Page = (typeof PAGES)[number];

/** What the player types for a reserve. */
export interface ReserveForm {
  /** Empty for money. */
  readonly good: string;
  readonly amount: string;
}

export const EMPTY_RESERVE: ReserveForm = { good: "", amount: "" };

/**
 * Waits until the view shows what a command did that ran at a tick. The answer to a command comes before that view,
 * and may overtake others that are on their way. It also ends when no view will come any more.
 */
function shown(store: MatchStore, ran: number): Promise<void> {
  // The answer to a command that was sent twice has no tick. The next view shows what it did.
  const tick = ran || (store.getState().view?.tick ?? 0) + 1;
  return new Promise((resolve) => {
    const look = () => {
      const { view, connection } = store.getState();
      if (!view || view.tick >= tick || connection.phase === "ended") {
        stop();
        resolve();
      }
    };
    const stop = store.subscribe(look);
    look();
  });
}

/** What the player does with standing orders. It outlives the panel, so that closing that loses no draft. */
export function useStandingOrders(store: MatchStore) {
  const orders = useOrders(store);
  const [page, setPage] = useState<Page>("Rules");
  const [form, setForm] = useState(EMPTY_FORM);
  const [reserve, setReserve] = useState(EMPTY_RESERVE);
  /** What was sent and does not show yet. */
  const [waiting, setWaiting] = useState<readonly Intention[]>([]);
  const busy = new Set<number | undefined>();
  const keeping: (string | undefined)[] = [];
  for (const { case: kind, value } of waiting) {
    if (kind === "putRule" || kind === "moveRule" || kind === "removeRule") {
      busy.add(value.rule);
    } else if (kind === "setReserve") {
      keeping.push(value.good);
    }
  }

  /** Sends an order, and says whether the server accepted it, once the view shows what it did. */
  async function send(intention: Intention): Promise<boolean> {
    setWaiting((now) => [...now, intention]);
    const outcome = await orders.ask(intention, describeOrdersProblem);
    const accepted = outcome.status === "accepted";
    if (accepted) {
      await shown(store, outcome.tick);
    }
    setWaiting((now) => now.filter((one) => one !== intention));
    return accepted;
  }

  function write(next: RuleForm) {
    orders.forget();
    setForm(next);
    setPage("Write a rule");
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
        setPage((now) => (now === "Write a rule" ? "Rules" : now));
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
    keeping,
    problem: orders.problem,
    forget: orders.forget,
  };
}

export type Orders = ReturnType<typeof useStandingOrders>;
