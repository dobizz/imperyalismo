import { useEffect, useState } from "react";
import { EventBridge } from "../../game/bridge";
import { GameView } from "../../game/GameView";
import { staticGeography } from "../../game/mapSource";
import { MatchMap } from "../../game/matchMap";
import { SoundControls } from "../../game/SoundControls";
import { sound } from "../../game/sound";
import { MatchStore } from "../../net/matchStore";
import { useBrowserAlerts } from "../account/browserAlerts";
import { DiplomacyPanel } from "../diplomacy/DiplomacyPanel";
import { EconomyPanel } from "../economy/EconomyPanel";
import { EncyclopediaOverMatch } from "../encyclopedia/EncyclopediaOverMatch";
import { HistoryPanel } from "../history/HistoryPanel";
import { useNations } from "../lobby/useNations";
import { MarketPanel } from "../market/MarketPanel";
import { Events } from "../military/Events";
import { OrdersPanel } from "../orders/OrdersPanel";
import { usePanels } from "../panel/usePanels";
import { Report } from "../report/Report";
import { KnowledgePanel } from "../technology/KnowledgePanel";
import { Guide, GuideButton } from "../tutorial/Guide";
import { useProgress } from "../tutorial/progress";
import { TutorialOver } from "../tutorial/TutorialOver";
import { UnitPanel } from "../units/UnitPanel";
import { Leave } from "./Leave";
import { MatchBar } from "./MatchBar";
import { measureBar } from "./measureBar";
import { OverScreen } from "./OverScreen";
import { Resign } from "./Resign";
import { SeatLetters } from "./SeatLetter";
import { useMatch } from "./useMatch";

/** The map of a match. Without an ID it is only the map of the world, in silence. */
export function MatchScreen({ id }: { id?: string }) {
  const [bridge] = useState(() => new EventBridge());
  return id ? (
    <EncyclopediaOverMatch bridge={bridge}>
      <PlayedMatch id={id} bridge={bridge} />
    </EncyclopediaOverMatch>
  ) : (
    <main style={FILL}>
      <GameView bridge={bridge} source={staticGeography} />
    </main>
  );
}

const FILL = { position: "fixed", inset: 0 } as const;

function PlayedMatch({ id, bridge }: { id: string; bridge: EventBridge }) {
  // The app gives each match a screen of its own. The store opens once the match runs.
  const [store] = useState(() => new MatchStore(id));
  const [map] = useState(() => new MatchMap(store));
  const state = useMatch(id, store, map);
  useBrowserAlerts(store, id);
  const { nationName } = useNations();
  const panels = usePanels();
  const { match, outcome } = state;
  const over = outcome !== undefined;
  const progress = useProgress(id);
  const tutorial = match?.tutorial === true;
  useEffect(() => {
    if (!over) {
      sound.playMusic("music.voyage");
      return () => sound.playMusic(undefined);
    }
  }, [over]);
  if (outcome && tutorial) {
    return <TutorialOver />;
  }
  if (outcome) {
    return <OverScreen {...{ id, outcome, nationName }} name={match?.name} />;
  }
  return (
    <SeatLetters seats={match?.seats}>
      <main style={FILL}>
        <GameView bridge={bridge} source={map.source} />
        <div className="over-map">
          <header ref={measureBar} className="match-bar">
            <MatchBar {...{ id, store, state, nationName }} />
            <EconomyPanel store={store} bridge={bridge} panels={panels} />
            <MarketPanel store={store} bridge={bridge} panels={panels} />
            <DiplomacyPanel store={store} bridge={bridge} panels={panels} />
            <OrdersPanel store={store} bridge={bridge} panels={panels} />
            <KnowledgePanel match={id} store={store} bridge={bridge} panels={panels} />
            <HistoryPanel match={id} store={store} bridge={bridge} panels={panels} />
            <Report store={store} bridge={bridge} panels={panels} />
            <SoundControls />
            {tutorial && <GuideButton progress={progress} />}
            <Leave {...{ match, bridge, nationName }} />
            {!tutorial && <Resign {...{ store, bridge, nationName }} />}
          </header>
          {tutorial && <Guide match={id} store={store} progress={progress} />}
          <Army store={store} bridge={bridge} nationName={nationName} />
        </div>
      </main>
    </SeatLetters>
  );
}

/** The units of the player and what happens to them. */
function Army({
  store,
  bridge,
  nationName,
}: {
  store: MatchStore;
  bridge: EventBridge;
  nationName: (key: string) => string;
}) {
  return (
    <>
      <Events store={store} bridge={bridge} nationName={nationName} />
      <UnitPanel store={store} bridge={bridge} nationName={nationName} />
    </>
  );
}
