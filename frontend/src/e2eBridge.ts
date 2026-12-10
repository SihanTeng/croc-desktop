// E2E-ONLY BRIDGE. The Playwright suite (e2e/helpers.mjs, e2e/teardown.mjs,
// e2e/dropzone.spec.js) drives the backend through window.go.main.App and
// simulates native file drops through window.runtime.EventsEmit. The app
// itself never reads these globals. Keep this surface to exactly what e2e/
// uses; remove an entry once no spec needs it.

import * as AppBindings from "../bindings/croc-desktop/app";
import { Events } from "@wailsio/runtime";

type E2EApp = Pick<
  typeof AppBindings,
  "CancelTransfer" | "IsTransferRunning" | "ClearHistory" | "ClearLogs"
>;

interface E2EGlobals {
  go: { main: { App: E2EApp } };
  runtime: { EventsEmit(name: string, data?: unknown): Promise<boolean> };
}

declare global {
  // eslint-disable-next-line @typescript-eslint/no-empty-object-type
  interface Window extends Partial<E2EGlobals> {}
}

export function installE2EBridge() {
  if (typeof window === "undefined") return;
  window.go = {
    main: {
      App: {
        CancelTransfer: AppBindings.CancelTransfer,
        IsTransferRunning: AppBindings.IsTransferRunning,
        ClearHistory: AppBindings.ClearHistory,
        ClearLogs: AppBindings.ClearLogs,
      },
    },
  };
  window.runtime = { EventsEmit: (name, data) => Events.Emit(name, data) };
}
