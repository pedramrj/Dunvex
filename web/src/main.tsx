import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "./styles.css";
import "./reserve.css";
import "./scene.css";
import App from "./App";
import { I18nProvider } from "./lib/i18n";
import { PrefsProvider } from "./lib/prefs";
import { followPresentation } from "./lib/present";
import { ToastProvider } from "./components/ui";
import { Tooltips } from "./components/Tooltips";

followPresentation();
createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <PrefsProvider>
      <I18nProvider>
        <ToastProvider>
          <App />
        </ToastProvider>
        <Tooltips />
      </I18nProvider>
    </PrefsProvider>
  </StrictMode>,
);
