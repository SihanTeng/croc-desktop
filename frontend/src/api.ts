// Typed wrappers around the Wails-bound Go backend and runtime events.
// Falls back gracefully in a plain browser (no Wails bridge), so the UI can
// be rendered standalone for design review.

import * as AppBindings from "../bindings/croc-desktop/app";
import { Events, Clipboard } from "@wailsio/runtime";

type WailsApp = {
  PickFiles(): Promise<string[]>;
  PickDirectory(): Promise<string>;
  PathsIsDir(paths: string[]): Promise<string[]>;
  GetDefaultDownloadDir(): Promise<string>;
  StartSend(paths: string[]): Promise<string>;
  StartSendText(text: string): Promise<string>;
  StartSendWithCode(paths: string[], code: string): Promise<string>;
  StartSendTextWithCode(text: string, code: string): Promise<string>;
  StartStoredSend(paths: string[]): Promise<void>;
  StartReceive(code: string, outDir: string): Promise<void>;
  GetShareInfo(): Promise<ShareInfo | null>;
  GetStoredTransfers(): Promise<StoreReceipt[]>;
  RevokeStoredTransfer(id: string): Promise<void>;
  NormalizeCode(input: string): Promise<string>;
  CancelTransfer(): Promise<void>;
  RespondAccept(accept: boolean): Promise<void>;
  RespondOverwrite(overwrite: boolean): Promise<void>;
  RespondSAS(match: boolean): Promise<void>;
  RespondConfirm(send: boolean): Promise<void>;
  GetMachineID(): Promise<string>;
  GetQrPng(text: string): Promise<string>;
  GetFileDataURL(path: string): Promise<string>;
  GetHistory(): Promise<HistoryItem[]>;
  ClearHistory(): Promise<void>;
  GetLogs(): Promise<LogEntry[]>;
  ClearLogs(): Promise<void>;
  IsTransferRunning(): Promise<boolean>;
  DecodeCodeFromFile(path: string): Promise<string>;
  DecodeCodeFromBase64(b64: string): Promise<string>;
  PickImage(): Promise<string>;
  GetSettings(): Promise<Settings>;
  SaveSettings(s: Settings): Promise<void>;
  GetAppInfo(): Promise<AppInfo>;
  StartRelay(ports: string[], password: string): Promise<void>;
  SSHHostSupported(): Promise<boolean>;
  SSHHost(cols: number, rows: number): Promise<SSHHostInfo>;
  SSHJoin(input: string, cols: number, rows: number): Promise<void>;
  SSHInput(data: string): Promise<void>;
  SSHResize(cols: number, rows: number): Promise<void>;
  SSHStop(): Promise<void>;
  GetSSHSession(): Promise<SSHSessionInfo>;
  StopRelay(): Promise<void>;
  GetRelayState(): Promise<RelayState>;
};

// Preview stubs keep the UI renderable for design review when no backend is
// present (plain browser). Live bindings are preferred when the Wails bridge
// is available.
const previewStub: Partial<WailsApp> = {
  GetSettings: () =>
    Promise.resolve({
      relayAddress: "croc.schollz.com",
      relayAddress6: "croc6.schollz.com",
      relayPassword: "pass123",
      relayPort: 9009,
      relayTransfers: 4,
      pake: "auto",
      curve: "p384",
      hashAlgorithm: "xxhash",
      transport: "auto",
      onlyLocal: false,
      disableLocal: false,
      noMultiplexing: false,
      multicast: "239.255.255.250",
      noCompress: false,
      overwrite: false,
      rename: false,
      confirm: false,
      ask: false,
      letters: false,
      downloadDir: "",
      socks5: "",
      httpProxy: "",
      zipFolder: false,
      gitIgnore: false,
      exclude: "",
      excludeFile: "",
      throttleUpload: "",
      ip: "",
      webUrl: "https://getcroc.com",
      storeUrl: "https://getcroc.com",
      storeDownloads: 1,
      storeExpiration: "1d",
      theme: "system",
      language: "system",
      savedCodes: [],
    }),
  GetAppInfo: () =>
    Promise.resolve({
      version: "0.2.0",
      crocVersion: "preview",
      defaultRelay: "croc.schollz.com",
      defaultRelay6: "croc6.schollz.com",
    }),
  GetDefaultDownloadDir: () => Promise.resolve(""),
  GetStoredTransfers: () => Promise.resolve([]),
  GetShareInfo: () => Promise.resolve(null),
  GetRelayState: () => Promise.resolve({ running: false }),
  GetSSHSession: () => Promise.resolve({ mode: "" }),
  SSHHostSupported: () => Promise.resolve(true),
};

const rejectingProxy = new Proxy(
  {},
  {
    get:
      () =>
      (..._args: unknown[]) =>
        Promise.reject(new Error("backend unavailable")),
  }
);

export const App: WailsApp = new Proxy(previewStub, {
  get: (target, prop: string | symbol) => {
    const bound = (AppBindings as Record<string, unknown>)[prop as string];
    if (typeof bound === "function") {
      return (...args: unknown[]) => {
        const result = (bound as (...a: unknown[]) => Promise<unknown>)(...args);
        if (result && typeof (result as Promise<unknown>).then === "function") {
          return (result as Promise<unknown>).catch((err: unknown) => {
            const stub = (target as Record<string, unknown>)[prop as string];
            if (typeof stub === "function") {
              return (stub as (...a: unknown[]) => unknown)(...args);
            }
            return Promise.reject(err);
          });
        }
        return result;
      };
    }
    return (target as Record<string, unknown>)[prop as string] ?? (rejectingProxy as any)[prop];
  },
}) as unknown as WailsApp;

// E2E bridge: Playwright helpers (and older snippets) call window.go.main.App
// and window.runtime.* — the v2 surface. Production UI uses App / onEvent /
// copyToClipboard above, which talk to v3 bindings and @wailsio/runtime.
// Keep this shim until e2e/ is updated to import bindings directly.
if (typeof window !== "undefined") {
  (window as any).go = { main: { App: AppBindings } };
  (window as any).runtime = {
    EventsOn: (name: string, cb: (data?: any) => void) =>
      Events.On(name, (ev: { data?: any }) => cb(ev?.data)),
    EventsOff: (...names: string[]) => {
      for (const n of names) Events.Off(n);
    },
    EventsEmit: (name: string, data?: any) => Events.Emit(name, data),
    ClipboardSetText: (text: string) =>
      Clipboard.SetText(text)
        .then(() => true)
        .catch(() => false),
  };
}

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

export interface HistoryFile {
  name: string;
  path?: string;
  size: number;
}

export interface HistoryItem {
  id: string;
  time: string;
  direction: "send" | "receive";
  status: "completed" | "cancelled" | "error";
  error?: string;
  isText?: boolean;
  text?: string;
  files?: HistoryFile[];
  totalFiles?: number;
  totalSize?: number;
  dir?: string;
}

export interface LogEntry {
  id: string;
  time: string;
  level: "debug" | "info" | "warn" | "error";
  source: string;
  message: string;
}

export interface SavedCode {
  name: string;
  code: string;
}

/** croc --confirm: both people compare these two words. */
export interface SASPayload {
  words: [string, string];
}

/** croc --ask: approve sending to this recipient machine. */
export interface ConfirmPayload {
  machineId: string;
}

/** What croc send prints for the recipient. */
export interface ShareInfo {
  code: string;
  command: string;
  webUrl?: string;
}

/** A finished stored upload (croc send --store). */
export interface StoredResult {
  id: string;
  browserUrl: string;
  token: string;
  expiresAt: string | Date;
  downloads: number;
}

/** A revocable stored upload; receipts are shared with the croc CLI. */
export interface StoreReceipt {
  id: string;
  origin: string;
  expiresAt: string | Date;
}

/** One croc ssh invitation, as the CLI prints it. */
export interface SSHInvite {
  code: string;
  command: string;
  browserUrl: string;
}

export interface SSHHostInfo {
  readWrite: SSHInvite;
  readOnly: SSHInvite;
  expiresAt: string | Date;
}

export interface SSHSessionInfo {
  mode: "" | "host" | "join";
  host?: SSHHostInfo | null;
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

export interface SSHEnded {
  detached: boolean;
  error?: string;
}

export type PakeMode = "auto" | "pq" | "spake2";
export type TransportMode = "auto" | "derp" | "relay";

export interface Settings {
  version?: number;
  relayAddress: string;
  relayAddress6: string;
  relayPassword: string;
  relayPort: number;
  relayTransfers: number;
  pake: PakeMode;
  curve: string;
  hashAlgorithm: string;
  transport: TransportMode;
  onlyLocal: boolean;
  disableLocal: boolean;
  noMultiplexing: boolean;
  multicast: string;
  noCompress: boolean;
  overwrite: boolean;
  rename: boolean;
  confirm: boolean;
  ask: boolean;
  letters: boolean;
  downloadDir: string;
  socks5: string;
  httpProxy: string;
  zipFolder: boolean;
  gitIgnore: boolean;
  exclude: string;
  excludeFile: string;
  throttleUpload: string;
  ip: string;
  webUrl: string;
  storeUrl: string;
  storeDownloads: number;
  storeExpiration: string;
  theme: "system" | "light" | "dark";
  language: string;
  savedCodes?: SavedCode[];
}

/** Product / engine metadata for the Settings about section. */
export interface AppInfo {
  version: string;
  crocVersion: string;
  defaultRelay: string;
  defaultRelay6: string;
}

export interface RelayState {
  running: boolean;
  ports?: string[];
  error?: string;
}

export type TransferStateName = "connecting" | "waiting" | "transferring" | "cancelled";

// Subscribe to a backend event; returns an unsubscribe function.
// v3 delivers a WailsEvent object; we unwrap .data for callers.
export function onEvent<T>(name: string, callback: (data: T) => void): () => void {
  try {
    return Events.On(name, (ev: { data?: T }) => callback(ev?.data as T));
  } catch {
    return () => {};
  }
}

export function copyToClipboard(text: string): Promise<boolean> {
  try {
    return Clipboard.SetText(text)
      .then(() => true)
      .catch(() => navigator.clipboard.writeText(text).then(() => true));
  } catch {
    return navigator.clipboard.writeText(text).then(() => true);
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
