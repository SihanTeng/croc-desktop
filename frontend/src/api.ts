// Typed wrappers around the Wails-bound Go backend and runtime events.
//
// The backend API type is derived from the generated bindings, so a Go-side
// signature change surfaces as a type error here instead of drifting from a
// hand-written copy. In a plain browser (no Wails bridge, e.g. `vite` for
// design review) a few read-only calls return preview stubs so the UI still
// renders; with a bridge, every call goes to the backend and its errors reach
// the caller untouched.

import * as AppBindings from "../bindings/croc-desktop/app";
import * as Models from "../bindings/croc-desktop/models";
import type { StoreReceipt as CliStoreReceipt } from "../bindings/github.com/schollz/croc/v11/src/cli/models";
import { Events, Clipboard } from "@wailsio/runtime";
import { errMsg } from "./errors";

type Bindings = typeof AppBindings;
type Promisified<F> = F extends (...args: infer A) => PromiseLike<infer R>
  ? (...args: A) => Promise<R>
  : never;

/** The bound Go App service, one method per generated binding. */
export type BackendApi = { [K in keyof Bindings]: Promisified<Bindings[K]> };

// ---- generated model types, re-exported under the names the views use ----

export type Settings = Models.Settings;
export type SavedCode = Models.SavedCode;
export type AppInfo = Models.AppInfo;
export type PathInfo = Models.PathInfo;
export type SSHSessionInfo = Models.SSHSessionInfo;
export type HistoryItem = Models.historyItem;
export type HistoryFile = Models.historyFile;
export type LogEntry = Models.logEntry;
export type RelayState = Models.relayState;
export type ShareInfo = Models.shareInfo;
export type SSHHostInfo = Models.sshHostInfo;
export type SSHInvite = Models.sshInvite;
export type StoreReceipt = CliStoreReceipt;

export type PakeMode = "auto" | "pq" | "spake2";
export type TransportMode = "auto" | "derp" | "relay";
export type ThemeSetting = "system" | "light" | "dark";

// ---- bridge detection ----

interface NativeBridgeWindow {
  chrome?: { webview?: { postMessage?: unknown } };
  webkit?: { messageHandlers?: { external?: { postMessage?: unknown } } };
  wails?: { invoke?: unknown };
}

/** true when the page runs inside a Wails webview (Windows, macOS/iOS, Android) */
function hasNativeBridge(): boolean {
  if (typeof window === "undefined") return false;
  const w = window as unknown as NativeBridgeWindow;
  return Boolean(
    w.chrome?.webview?.postMessage ||
    w.webkit?.messageHandlers?.external?.postMessage ||
    typeof w.wails?.invoke === "function"
  );
}

let bridge: Promise<boolean> | null = null;

/**
 * Resolves whether a Wails backend answers bound calls. Inside a webview the
 * answer is immediate. Otherwise (server mode, used by E2E, or a plain
 * browser) one cheap call decides it: a server-mode backend answers with a
 * JSON boolean, while a static/dev server answers 404 or an HTML page.
 */
export function backendAvailable(): Promise<boolean> {
  if (!bridge) {
    bridge = hasNativeBridge()
      ? Promise.resolve(true)
      : AppBindings.IsTransferRunning().then(
          (r) => typeof r === "boolean",
          () => false
        );
  }
  return bridge;
}

// Preview stubs keep the UI renderable for design review when no backend is
// present. They are never used when a bridge exists.
const previewStub: Partial<BackendApi> = {
  GetSettings: () =>
    Promise.resolve(
      Models.Settings.createFrom({
        relayAddress: "croc.schollz.com",
        relayAddress6: "croc6.schollz.com",
        relayPassword: "pass123",
        relayPort: 9009,
        relayTransfers: 4,
        pake: "auto",
        curve: "p384",
        hashAlgorithm: "xxhash",
        transport: "auto",
        multicast: "239.255.255.250",
        webUrl: "https://getcroc.com",
        storeUrl: "https://getcroc.com",
        storeDownloads: 1,
        storeExpiration: "1d",
        theme: "system",
        language: "system",
        savedCodes: [],
      })
    ),
  GetAppInfo: () =>
    Promise.resolve(
      Models.AppInfo.createFrom({
        version: "0.0.0-preview",
        crocVersion: "preview",
        defaultRelay: "croc.schollz.com",
        defaultRelay6: "croc6.schollz.com",
      })
    ),
  GetDefaultDownloadDir: () => Promise.resolve(""),
  GetStoredTransfers: () => Promise.resolve([]),
  GetShareInfo: () => Promise.resolve(null),
  GetHistory: () => Promise.resolve([]),
  GetLogs: () => Promise.resolve([]),
  GetRelayState: () => Promise.resolve(Models.relayState.createFrom({ running: false })),
  GetSSHSession: () => Promise.resolve(Models.SSHSessionInfo.createFrom({ mode: "" })),
  SSHHostSupported: () => Promise.resolve(true),
  IsTransferRunning: () => Promise.resolve(false),
};

function wrap(name: string, bound: (...args: unknown[]) => PromiseLike<unknown>) {
  return async (...args: unknown[]) => {
    if (await backendAvailable()) return bound(...args);
    const stub = (
      previewStub as Record<string, ((...a: unknown[]) => Promise<unknown>) | undefined>
    )[name];
    if (stub) return stub(...args);
    throw new Error("backend unavailable (browser preview)");
  };
}

export const App = Object.fromEntries(
  Object.entries(AppBindings).map(([name, fn]) => [
    name,
    wrap(name, fn as (...args: unknown[]) => PromiseLike<unknown>),
  ])
) as BackendApi;

// ---- event payloads (not covered by the generated bindings) ----

export interface FileEntry {
  name: string;
  folder: string;
  size: number;
}

export interface AcceptPayload {
  files: FileEntry[];
  totalSize: number;
  totalFolders: number;
  senderId: string;
  isText: boolean;
}

export interface OverwritePayload {
  path: string;
  resumePct: number;
}

export interface ProgressPayload {
  filename: string;
  bytesDone: number;
  bytesTotal: number;
  filesDone: number;
  filesTotal: number;
}

export interface ReceivedFile {
  name: string;
  path: string;
  size: number;
}

export interface DonePayload {
  isText: boolean;
  text?: string;
  files?: ReceivedFile[];
}

/** croc --confirm: both people compare these two words. */
export interface SASPayload {
  words: [string, string];
}

/** croc --ask: approve sending to this recipient machine. */
export interface ConfirmPayload {
  machineId: string;
}

/** A finished stored upload (croc send --store). */
export interface StoredResult {
  id: string;
  browserUrl: string;
  token: string;
  expiresAt: string | Date;
  downloads: number;
}

/** A guest connection's progress (ssh:state). */
export interface SSHState {
  state: "connecting" | "connected" | "disconnected" | "reconnecting" | "detached";
  role?: string;
  transport?: string;
  attempt?: number;
  retryInSeconds?: number;
  error?: string;
}

export interface SSHParticipants {
  role: string;
  connected: boolean;
  attachments: number;
}

/** ssh:ended; error carries the start error when hosting fails to start. */
export interface SSHEnded {
  detached: boolean;
  error?: string;
}

export type TransferStateName = "connecting" | "waiting" | "transferring" | "cancelled";

// Subscribe to a backend event; returns an unsubscribe function.
// v3 delivers a WailsEvent object; we unwrap .data for callers.
export function onEvent<T>(name: string, callback: (data: T) => void): () => void {
  try {
    return Events.On(name, (ev: { data?: T }) => callback(ev?.data as T));
  } catch (e) {
    console.warn(`subscribing to ${name}:`, errMsg(e));
    return () => {};
  }
}

/** Copy text; resolves false (never rejects) when no clipboard is usable. */
export async function copyToClipboard(text: string): Promise<boolean> {
  try {
    await Clipboard.SetText(text);
    return true;
  } catch {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch (e) {
      console.warn("clipboard:", errMsg(e));
      return false;
    }
  }
}

export function formatBytes(n: number): string {
  if (!n || n < 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  let v = n;
  while (v >= 1000 && i < units.length - 1) {
    v /= 1000;
    i++;
  }
  return `${v >= 100 ? Math.round(v) : v.toFixed(1)} ${units[i]}`;
}
