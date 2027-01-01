import { useState } from "react";
import type { PanelKey } from "./panels";

/** Which panel is open over the map. There is room for one at a time. */
export interface Panels {
  /** Empty while none is open. */
  readonly open: PanelKey | "";
  readonly show: (panel: PanelKey | "") => void;
}

export function usePanels(): Panels {
  const [open, show] = useState<PanelKey | "">("");
  return { open, show };
}
