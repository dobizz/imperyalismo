import { useEffect, useState } from "react";
import { request } from "../../net/api";

export interface Nation {
  key: string;
  name: string;
}

/** The nations that players can get. The list is empty until it has loaded. */
export function useNations(): { nations: Nation[]; nationName: (key: string) => string } {
  const [nations, setNations] = useState<Nation[]>([]);
  useEffect(() => {
    let wanted = true;
    request<{ nations: Nation[] }>("GET", "/api/nations").then(
      (answer) => wanted && setNations(answer.nations),
      // Without the list a nation appears by its key, which is readable.
      () => {},
    );
    return () => {
      wanted = false;
    };
  }, []);
  return { nations, nationName: (key) => nations.find((n) => n.key === key)?.name ?? key };
}
