/** The English texts, which are the source of all others. One file for each part of the client. */
import { account } from "./account";
import { admin } from "./admin";
import { agents } from "./agents";
import { app } from "./app";
import { diplomacy } from "./diplomacy";
import { economy } from "./economy";
import { encyclopedia } from "./encyclopedia";
import { espionage } from "./espionage";
import { governance } from "./governance";
import { guide } from "./guide";
import { history } from "./history";
import { lobby } from "./lobby";
import { map } from "./map";
import { market } from "./market";
import { match } from "./match";
import { military } from "./military";
import { orders } from "./orders";
import { panel } from "./panel";
import { report } from "./report";
import { results } from "./results";
import { store } from "./store";
import { technology } from "./technology";
import { tutorial } from "./tutorial";
import { units } from "./units";

export const en = {
  account,
  admin,
  agents,
  app,
  diplomacy,
  economy,
  encyclopedia,
  espionage,
  governance,
  guide,
  history,
  lobby,
  map,
  market,
  match,
  military,
  orders,
  panel,
  report,
  results,
  store,
  technology,
  tutorial,
  units,
} as const;

/** The texts of any language: a translation without one of the keys does not pass the type check. */
export type Messages = {
  readonly [Area in keyof typeof en]: { readonly [Key in keyof (typeof en)[Area]]: string };
};
