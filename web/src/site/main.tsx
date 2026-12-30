import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "./app.css";
import { App } from "./App";
import { applyDesign } from "./design";
import { applyTheme } from "./theme";

// Before the first paint; with "device", follow the device as it changes.
applyTheme();
matchMedia("(prefers-color-scheme: light)").addEventListener("change", () => applyTheme());

// The new design's styles come first, so the page never shows without them.
void applyDesign()
  .catch(() => undefined)
  .then(() =>
    createRoot(document.getElementById("root")!).render(
      <StrictMode>
        <App />
      </StrictMode>,
    ),
  );
