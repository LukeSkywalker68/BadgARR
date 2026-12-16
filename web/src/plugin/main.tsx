import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "../site/app.css";
import "./plugin.css";
import { PluginApp } from "./PluginApp";

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <PluginApp />
  </StrictMode>,
);
