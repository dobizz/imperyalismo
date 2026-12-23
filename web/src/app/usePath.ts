import { useSyncExternalStore } from "react";

/** Calls onChange when the address changes, in the path or after "#". */
export function subscribe(onChange: () => void) {
  window.addEventListener("popstate", onChange);
  return () => window.removeEventListener("popstate", onChange);
}

/** Returns the path in the address bar, and follows the back and forward buttons. */
export function usePath(): string {
  return useSyncExternalStore(subscribe, () => window.location.pathname);
}

/** Opens another page of the game without loading the document again. */
export function navigate(path: string) {
  window.history.pushState(null, "", path);
  // Browsers report only their own buttons.
  window.dispatchEvent(new PopStateEvent("popstate"));
}
