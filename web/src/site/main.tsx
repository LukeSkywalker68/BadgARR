import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "./app.css";
import { App } from "./App";
import { applyTheme } from "./theme";

// Before the first paint; with "device", follow the device as it changes.
applyTheme();
matchMedia("(prefers-color-scheme: light)").addEventListener("change", () => applyTheme());

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
