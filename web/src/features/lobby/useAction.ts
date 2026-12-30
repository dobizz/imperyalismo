import { useState } from "react";
import { ApiError } from "../../net/api";
import { explain } from "./lobby";

/**
 * Runs one change at a time, and explains why the last one did not work. `texts` explains the
 * refusals, by code, for which this place has better words. `refusal` is the code of the last one, or empty.
 */
export function useAction(texts?: Record<string, string>) {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const [refusal, setRefusal] = useState("");
  async function run(action: () => Promise<void>) {
    setBusy(true);
    setProblem("");
    setRefusal("");
    try {
      await action();
    } catch (error) {
      setProblem(explain(error, texts));
      setRefusal(error instanceof ApiError ? error.code : "");
    }
    setBusy(false);
  }
  return { busy, problem, refusal, run };
}
