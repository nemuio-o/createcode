import React from "react";
import { createRoot } from "react-dom/client";
import App from "./App";
import { bootstrap } from "./startup";
import { applyPlatformAttributes, isNativeWindowLocation, platformInfo } from "./features/app/platform";
import { applyTextSize, loadTextSize } from "./features/app/textSize";
import { watchInstallPrompt } from "./features/app/pwa";
import "./tokens.css";
import "./styles.css";
import "./features/models/model-picker.css";
import "./features/conversation/conversationExtras.css";
import "./features/composer/composer.css";
import "./features/workspace/workPanes.css";
import "./features/conversation/rewindPreview.css";
import "./features/conversation/planPanel.css";
import "./features/conversation/decisionDock.css";
import "./features/conversation/compactControl.css";
import "./features/conversation/conversationLayout.css";
import "./features/settings/phase4Settings.css";
import "./features/settings/folderAccess.css";
import "./features/settings/mcpSignIn.css";
import "./features/settings/closeBehavior.css";
import "./features/settings/settingsLayout.css";
import "./features/search/searchLayout.css";
import "./features/app/frameLayout.css";
import "./features/details/details.css";
import "./features/app/surfaces.css";
import "./features/app/nativeChrome.css";
import "./controls.css";

const runtimeModule = ["/wails", "runtime.js"].join("/");

applyPlatformAttributes(document.documentElement, platformInfo());

applyTextSize(loadTextSize());

watchInstallPrompt();

void bootstrap({
  root: document.getElementById("root")!,
  native: isNativeWindowLocation(window.location),
  loadRuntime: () => import(/* @vite-ignore */ runtimeModule),
  reload: () => window.location.reload(),
  render: () => {
    createRoot(document.getElementById("root")!).render(
      <React.StrictMode>
        <App />
      </React.StrictMode>,
    );
  },
});

