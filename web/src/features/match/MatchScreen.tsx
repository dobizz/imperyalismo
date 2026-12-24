import { useEffect, useState } from "react";
import { EventBridge } from "../../game/bridge";
import { GameView } from "../../game/GameView";
import { staticGeography } from "../../game/mapSource";
import { MatchMap } from "../../game/matchMap";
import { SoundControls } from "../../game/SoundControls";
import { sound } from "../../game/sound";
import { MatchStore } from "../../net/matchStore";
import { EconomyPanel } from "../economy/EconomyPanel";
import { MarketPanel } from "../market/MarketPanel";
import { usePanels } from "../panel/usePanels";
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
        <header className="match-bar">
          <MatchBar id={id} store={store} map={map} />
          <EconomyPanel store={store} bridge={bridge} panels={panels} />
          <MarketPanel store={store} bridge={bridge} panels={panels} />
          <KnowledgePanel match={id} store={store} bridge={bridge} panels={panels} />
          <SoundControls />
          <UnitPanel store={store} bridge={bridge} />
        </header>
      )}
    </main>
  );
}
