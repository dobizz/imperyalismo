import { useState } from "react";
import { EventBridge } from "../../game/bridge";
import { GameView } from "../../game/GameView";
import { MatchBar } from "./MatchBar";

/** The map of a match. Without an ID it is only the map of the world. */
export function MatchScreen({ id }: { id?: string }) {
  const [bridge] = useState(() => new EventBridge());
  return (
    <main style={{ position: "fixed", inset: 0 }}>
      <GameView bridge={bridge} />
      {id && (
        <header className="match-bar">
          <MatchBar id={id} />
        </header>
      )}
    </main>
  );
}
