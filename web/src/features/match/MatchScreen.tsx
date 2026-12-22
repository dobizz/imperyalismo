import { useState } from "react";
import { EventBridge } from "../../game/bridge";
import { GameView } from "../../game/GameView";

export function MatchScreen() {
  const [bridge] = useState(() => new EventBridge());
  return (
    <main style={{ position: "fixed", inset: 0 }}>
      <GameView bridge={bridge} />
    </main>
  );
}
