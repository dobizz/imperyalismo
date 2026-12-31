import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { startLanguage } from "./i18n";

const root = document.getElementById("root");
if (!root) {
  throw new Error("missing #root element");
}

await startLanguage();
// Only now, because modules read their texts once, when they are loaded.
const { App } = await import("./app/App");

createRoot(root).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
