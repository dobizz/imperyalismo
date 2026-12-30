import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import type { EventBridge } from "../../game/bridge";
import { hexCentre, WORLD_HEIGHT, WORLD_TOP, WORLD_WIDTH } from "../../game/hex";
import { MAP_COLUMNS } from "../../game/worldMap";
import { formatFacts, t } from "../../i18n";
import type { MatchStore } from "../../net/matchStore";
import type { View } from "../../net/view";
import type { TreatyKey } from "../diplomacy/useDiplomacy";
import { useCatalogue } from "../economy/catalogue";
import { AboutNames } from "../encyclopedia/NameLink";
import { Swatch } from "../governance/Legend";
import { useMapOverlay } from "../match/useMapOverlay";
import { AWAY_TICKS } from "../report/away";
import { type Alert, describeAlert, dismiss, messageAlerts, NO_ALERTS, nextAlerts } from "./alerts";
import { CampaignState } from "./SiegeSection";
import { campaignsOf, describeCampaign, marksOf } from "./sieges";
import { LAND_LOOK, SEA_LOOK, SUPPLY_OVERLAY } from "./supply";
import { treatyKey } from "./treatyAlerts";

/** Moves the map so that a hex is in the middle. */
export function lookAt(bridge: EventBridge, hex: number) {
  const { x, y } = hexCentre(hex % MAP_COLUMNS, Math.floor(hex / MAP_COLUMNS));
  bridge.emit("centreOn", { x: (x / WORLD_WIDTH) % 1, y: (y - WORLD_TOP) / WORLD_HEIGHT });
}

/** Beside the map: what has just happened, the sieges, occupations and blockades, and the switch for supply. */
export function Events({
  store,
  bridge,
  nationName,
}: {
  store: MatchStore;
  bridge: EventBridge;
  nationName: (key: string) => string;
}) {
  const [alerts, setAlerts] = useAlerts(store);
  const view = useSyncExternalStore(store.subscribe, () => store.getState().view);
  const campaigns = view ? campaignsOf(view) : [];
  useMarks(bridge, view);
  const { catalogue } = useCatalogue(alerts.list.length + campaigns.length > 0);
  if (!view) {
    return null;
  }
  const shown = alerts.list.filter(({ dismissed }) => !dismissed);
  const describe = (alert: Alert) =>
    describeAlert(alert, placeOf(alert, view, catalogue.province), nationName);
  return (
    <div className="events">
      <SupplySwitch store={store} bridge={bridge} />
      <Announcer alerts={shown} describe={describe} />
      {shown.length > 0 && (
        <section aria-label={t("military.alerts")}>
          <ul>
            {shown.toReversed().map((alert) => {
              const { id, hex } = alert;
              const words = describe(alert);
              return (
                <li key={id} className="alert">
                  {hex === undefined ? (
                    <span className="grow">{words}</span>
                  ) : (
                    <button
                      type="button"
                      className="link grow"
                      title={t("military.showItOnTheMap")}
                      onClick={() => lookAt(bridge, hex)}
                    >
                      {words}
                    </button>
                  )}
                  {hex !== undefined && <AboutNames text={words} />}
                  <button
                    type="button"
                    className="button quiet"
                    aria-label={t("military.dismiss", { words })}
                    onClick={() => setAlerts((old) => dismiss(old, id))}
                  >
                    ×
                  </button>
                </li>
              );
            })}
          </ul>
        </section>
      )}
      {campaigns.length > 0 && (
        <section aria-label={t("military.siegesOccupationsAndBlockades")}>
          <ul>
            {campaigns.map((campaign) => {
              const { key, hex } = campaign;
              const name = describeCampaign(campaign, {
                nation: nationName,
                province: catalogue.province,
              });
              return (
                <li key={key} className={campaign.own ? "campaign" : "campaign threat"}>
                  {hex === undefined ? (
                    <strong>{name}</strong>
                  ) : (
                    <button
                      type="button"
                      className="link"
                      title={t("military.showItOnTheMap")}
                      onClick={() => lookAt(bridge, hex)}
                    >
                      {name}
                    </button>
                  )}
                  {hex !== undefined && <AboutNames text={name} />}
                  <CampaignState campaign={campaign} name={name} />
                </li>
              );
            })}
          </ul>
        </section>
      )}
    </div>
  );
}

/** Where an alert happened, or empty. */
function placeOf({ province, hex }: Alert, view: View, name: (key: string) => string): string {
  const key =
    province ??
    (hex === undefined
      ? ""
      : view.hexes[Math.floor(hex / MAP_COLUMNS)]?.[hex % MAP_COLUMNS]?.province);
  return key ? name(key) : "";
}

function useAlerts(store: MatchStore) {
  const [alerts, setAlerts] = useState(NO_ALERTS);
  useEffect(() => {
    let before = store.getState().view;
    const disbanded = new Set<bigint>();
    const closed = new Set<string>();
    let heard = store.getState().chat?.messages.at(-1)?.id ?? 0;
    return store.subscribe(() => {
      const { view, pending, chat } = store.getState();
      const last = chat?.messages.at(-1)?.id ?? heard;
      if (chat && view && last > heard) {
        // What was said before the player came is no news, and neither is what is for all.
        const senders = chat.messages
          .filter(({ id, live, recipient }) => id > heard && live && recipient === view.nation)
          .map(({ sender }) => sender);
        setAlerts((alerts) => messageAlerts(alerts, senders, view.tick));
        heard = last;
      }
      for (const { intention } of pending) {
        if (intention.case === "disbandUnit") {
          disbanded.add(intention.value.unit as bigint);
        } else if (intention.case === "closeTreatyProposal") {
          const { nation, number } = intention.value as TreatyKey;
          closed.add(treatyKey({ nation, number }));
        }
      }
      if (view && before && view !== before) {
        // After a long absence the report says what happened, and only what is over goes.
        const old = view.tick - before.tick < AWAY_TICKS ? before : view;
        const now = view;
        const [gone, ended] = [new Set(disbanded), new Set(closed)];
        setAlerts((alerts) => nextAlerts(alerts, old, now, gone, ended));
      }
      before = view ?? before;
    });
  }, [store]);
  return [alerts, setAlerts] as const;
}

/** Shows the sieges, occupations and blockades at their towns, also on a map that has just loaded. */
function useMarks(bridge: EventBridge, view: View | null) {
  const marks = view ? marksOf(campaignsOf(view)) : [];
  // Most views change nothing here, and a new list would be drawn again.
  const text = JSON.stringify(marks);
  const latest = useRef(marks);
  latest.current = marks;
  // biome-ignore lint/correctness/useExhaustiveDependencies: the text says whether the marks changed.
  useEffect(() => {
    const controller = new AbortController();
    const tell = () => bridge.emit("sieges", latest.current);
    tell();
    bridge.on("ready", tell, controller.signal);
    return () => controller.abort();
  }, [bridge, text]);
}

/** Reads out each new alert once, and not again when it changes or when another goes. */
function Announcer({
  alerts,
  describe,
}: {
  alerts: readonly Alert[];
  describe: (alert: Alert) => string;
}) {
  const heard = useRef(0);
  /** As they were when they were new. Only their names may come later, with the catalogue. */
  const [news, setNews] = useState<readonly Alert[]>([]);
  useEffect(() => {
    const fresh = alerts.filter(({ id }) => id > heard.current);
    if (fresh.length > 0) {
      heard.current = Math.max(...fresh.map(({ id }) => id));
      setNews(fresh);
    }
  });
  return (
    <p role="status" className="unseen">
      {formatFacts(news.map(describe), " ")}
    </p>
  );
}

function SupplySwitch({ store, bridge }: { store: MatchStore; bridge: EventBridge }) {
  const [on, setOn] = useState(false);
  useMapOverlay(store, bridge, on ? SUPPLY_OVERLAY : undefined, () => setOn(false));
  return (
    <section aria-label={t("military.supply")} className="supply">
      <button
        type="button"
        className="button quiet"
        aria-pressed={on}
        title={t("military.colourWhatTheSupplyOfYour")}
        onClick={() => setOn(!on)}
      >
        {t("military.supply")}
      </button>
      {on && (
        <ul className="legend" aria-label={t("military.legend")}>
          <li>
            <Swatch look={LAND_LOOK} />
            {t("military.landUnitsAreSupplied")}
          </li>
          <li>
            <Swatch look={SEA_LOOK} />
            {t("military.shipsAreSupplied")}
          </li>
          <li>{t("military.withoutAColourOutOfReach")}</li>
        </ul>
      )}
    </section>
  );
}
