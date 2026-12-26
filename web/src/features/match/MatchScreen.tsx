import { useEffect, useState } from "react";
import { EventBridge } from "../../game/bridge";
import { GameView } from "../../game/GameView";
import { staticGeography } from "../../game/mapSource";
import { MatchMap } from "../../game/matchMap";
import { SoundControls } from "../../game/SoundControls";
import { sound } from "../../game/sound";
import { MatchStore } from "../../net/matchStore";
import { DiplomacyPanel } from "../diplomacy/DiplomacyPanel";
import { EconomyPanel } from "../economy/EconomyPanel";
import { useNations } from "../lobby/useNations";
import { MarketPanel } from "../market/MarketPanel";
import { Events } from "../military/Events";
import { OrdersPanel } from "../orders/OrdersPanel";
import { usePanels } from "../panel/usePanels";
import { Report } from "../report/Report";
import { KnowledgePanel } from "../technology/KnowledgePanel";
import { UnitPanel } from "../units/UnitPanel";
import { MatchBar } from "./MatchBar";

/** The map of a match. Without an ID it is only the map of the world, in silence. */
export function MatchScreen({ id }: { id?: string }) {
  const [bridge] = useState(() => new EventBridge());
  // The app gives each match a screen of its own. MatchBar opens the store once the match runs.
  const [store] = useState(() => new MatchStore(id ?? ""));
  const [map] = useState(() => new MatchMap(store));
  const panels = usePanels();
  useEffect(() => {
    if (id) {
      sound.playMusic("music.voyage");
      return () => sound.playMusic(undefined);
    }
  }, [id]);
  return (
    <main style={{ position: "fixed", inset: 0 }}>
      <GameView bridge={bridge} source={id ? map.source : staticGeography} />
      {id && (
        <div className="over-map">
          <header className="match-bar">
            <MatchBar id={id} store={store} map={map} />
            <EconomyPanel store={store} bridge={bridge} panels={panels} />
            <MarketPanel store={store} bridge={bridge} panels={panels} />
            <DiplomacyPanel store={store} bridge={bridge} panels={panels} />
            <OrdersPanel store={store} bridge={bridge} panels={panels} />
            <KnowledgePanel match={id} store={store} bridge={bridge} panels={panels} />
            <Report store={store} bridge={bridge} panels={panels} />
            <SoundControls />
          </header>
          <Army store={store} bridge={bridge} />
        </div>
      )}
    </main>
  );
}

/** The units of the player and what happens to them. */
function Army({ store, bridge }: { store: MatchStore; bridge: EventBridge }) {
  const { nationName } = useNations();
  return (
    <>
      <Events store={store} bridge={bridge} nationName={nationName} />
      <UnitPanel store={store} bridge={bridge} nationName={nationName} />
    </>
  );
}
