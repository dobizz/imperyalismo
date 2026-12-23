import { useState } from "react";
import { explain } from "./lobby";

/**
 * Runs one change at a time, and explains why the last one did not work. `texts` explains the
 * refusals, by code, for which this place has better words.
 */
export function useAction(texts?: Record<string, string>) {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  async function run(action: () => Promise<void>) {
    setBusy(true);
    setProblem("");
    try {
      await action();
    } catch (error) {
      setProblem(explain(error, texts));
    }
    setBusy(false);
  }
  return { busy, problem, run };
}
