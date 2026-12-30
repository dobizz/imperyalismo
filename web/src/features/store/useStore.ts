import { usePolled } from "../lobby/usePolled";
import { STORE_API, type Store } from "./store";

const CALM = 60_000;
const WAITING = 5000;

/** What the server knows about the purchases of the player. `waiting` asks more often, for news of a payment. */
export const useStore = (waiting = false) => usePolled<Store>(STORE_API, waiting ? WAITING : CALM);
