import { useState } from "react";

/** Which panel is open over the map. There is room for one at a time. */
export interface Panels {
  /** Its name, or empty. */
  readonly open: string;
  readonly show: (name: string) => void;
}

export function usePanels(): Panels {
  const [open, show] = useState("");
  return { open, show };
}
