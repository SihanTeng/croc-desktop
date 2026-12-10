import React from "react";
import ReactDOM from "react-dom/client";
import App from "./App";
import { installE2EBridge } from "./e2eBridge";
import "./styles.css";

installE2EBridge();

ReactDOM.createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>
);
