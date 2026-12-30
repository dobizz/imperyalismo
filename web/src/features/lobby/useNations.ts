import { useEffect, useState } from "react";
import { request } from "../../net/api";
import { mark } from "../encyclopedia/names";

export interface Nation {
  key: string;
  name: string;
}

interface Answer {
  nations: Nation[];
  /** Nations that no player can get. Missing if the server is older than the client. */
  minor?: Nation[];
}

const linked = (nations: Nation[]) =>
  nations.map(({ key, name }) => ({ key, name: mark("nation", key, name) }));

/**
 * The nations that players can get, and the names of these and of the minor ones. The list is empty until it has loaded.
 * The names open their pages.
 */
export function useNations(): { nations: Nation[]; nationName: (key: string) => string } {
  const [{ nations, minor = [] }, setAnswer] = useState<Answer>({ nations: [] });
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    request<Answer>("GET", "/api/nations", undefined, signal).then(
      ({ nations = [], minor = [] }) =>
        !signal.aborted && setAnswer({ nations: linked(nations), minor: linked(minor) }),
      // Without the list a nation appears by its key, which is readable.
      () => {},
    );
    return () => controller.abort();
  }, []);
  return {
    nations,
    nationName: (key) => [...nations, ...minor].find((n) => n.key === key)?.name ?? key,
  };
}
