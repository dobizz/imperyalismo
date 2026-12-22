import { MatchScreen } from "../features/match/MatchScreen";
import { usePath } from "./usePath";

export function App() {
  if (usePath() === "/match") {
    return <MatchScreen />;
  }
  return (
    <main>
      <h1>Imperyalismo</h1>
      <p>A real-time strategy game of trade, diplomacy and war, starting in 1500.</p>
    </main>
  );
}
