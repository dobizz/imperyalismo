import { useEffect, useState } from "react";
import { EventBridge } from "../../game/bridge";
import { GameView } from "../../game/GameView";
import { SoundControls } from "../../game/SoundControls";
import { sound } from "../../game/sound";
import { MatchStore } from "../../net/matchStore";
import { MatchBar } from "./MatchBar";

/** The map of a match. Without an ID it is only the map of the world, in silence. */
export function MatchScreen({ id }: { id?: string }) {
  const [bridge] = useState(() => new EventBridge());
  // The app gives each match a screen of its own. MatchBar opens the store once the match runs.
  const [store] = useState(() => new MatchStore(id ?? ""));
  useEffect(() => {
    if (id) {
      sound.playMusic("music.voyage");
      return () => sound.playMusic(undefined);
    }
  }, [id]);
  return (
    <main style={{ position: "fixed", inset: 0 }}>
      <GameView bridge={bridge} />
      {id && (
        <header className="match-bar">
          <MatchBar id={id} store={store} />
          <SoundControls />
        </header>
      )}
    </main>
  );
}
