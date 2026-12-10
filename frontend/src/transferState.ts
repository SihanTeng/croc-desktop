// Pure state machine for the single global transfer, driven by backend
// events and by the views starting a transfer. Kept free of React and of the
// Wails runtime so it can be unit-tested.

import type {
  AcceptPayload,
  ConfirmPayload,
  DonePayload,
  OverwritePayload,
  ProgressPayload,
  SASPayload,
  ShareInfo,
  StoredResult,
  TransferStateName,
} from "./api";

export type Direction = "send" | "receive";

export type Phase = TransferStateName | "idle" | "done" | "error";

export interface TransferData {
  direction: Direction | null;
  phase: Phase;
  code: string;
  /** a start call is in flight (begin() ran, the call has not settled) */
  starting: boolean;
  progress: ProgressPayload | null;
  lastProgressAt: number | null;
  accept: AcceptPayload | null;
  overwrite: OverwritePayload | null;
  sas: SASPayload | null;
  confirm: ConfirmPayload | null;
  share: ShareInfo | null;
  stored: StoredResult | null;
  result: DonePayload | null;
  error: string | null;
}

export const initialTransfer: TransferData = {
  direction: null,
  phase: "idle",
  code: "",
  starting: false,
  progress: null,
  lastProgressAt: null,
  accept: null,
  overwrite: null,
  sas: null,
  confirm: null,
  share: null,
  stored: null,
  result: null,
  error: null,
};

export type TransferAction =
  | { type: "state"; state: TransferStateName }
  | { type: "progress"; progress: ProgressPayload; at: number }
  | { type: "accept"; payload: AcceptPayload | null }
  | { type: "overwrite"; payload: OverwritePayload | null }
  | { type: "sas"; payload: SASPayload | null }
  | { type: "confirm"; payload: ConfirmPayload | null }
  | { type: "share"; share: ShareInfo | null }
  | { type: "stored"; stored: StoredResult }
  | { type: "done"; result: DonePayload }
  | { type: "error"; error: string }
  | { type: "begin"; direction: Direction }
  | { type: "started"; code: string }
  | { type: "startFailed"; cancelled: boolean }
  | { type: "reset" };

// prompts that cannot outlive the transfer
const noPrompts = { accept: null, overwrite: null, sas: null, confirm: null };

export function isLive(phase: Phase): boolean {
  return phase === "connecting" || phase === "waiting" || phase === "transferring";
}

export function isFinished(phase: Phase): boolean {
  return phase === "done" || phase === "error" || phase === "cancelled";
}

export function transferReducer(s: TransferData, a: TransferAction): TransferData {
  switch (a.type) {
    case "state":
      if (a.state === "cancelled") return { ...s, ...noPrompts, phase: "cancelled" };
      // a late state event must not revive a finished transfer
      if (isFinished(s.phase)) return s;
      return { ...s, phase: a.state };
    case "progress": {
      // throttled/late progress after the end (or before any start) is noise
      if (!isLive(s.phase)) return s;
      const prev = s.progress;
      let progress = a.progress;
      if (
        prev &&
        prev.filename === progress.filename &&
        prev.filesDone === progress.filesDone &&
        progress.bytesDone < prev.bytesDone
      ) {
        // never move backwards within the same file
        progress = { ...progress, bytesDone: prev.bytesDone };
      }
      return { ...s, progress, lastProgressAt: a.at, phase: "transferring" };
    }
    case "accept":
      return { ...s, accept: a.payload };
    case "overwrite":
      return { ...s, overwrite: a.payload };
    case "sas":
      return { ...s, sas: a.payload };
    case "confirm":
      return { ...s, confirm: a.payload };
    case "share":
      return { ...s, share: a.share };
    case "stored":
      return { ...s, stored: a.stored };
    case "done":
      return {
        ...s,
        ...noPrompts,
        result: a.result,
        phase: "done",
        progress: null,
        lastProgressAt: null,
      };
    case "error":
      return { ...s, ...noPrompts, error: a.error, phase: "error" };
    case "begin":
      // runs before the start call, so nothing of the new transfer can have
      // arrived yet: drop everything left from the previous one
      return { ...initialTransfer, direction: a.direction, phase: "connecting", starting: true };
    case "started": {
      // The start call resolved. Events may already have moved the
      // transfer on (prompts, a terminal phase, the share info); keep them.
      const share = s.share && s.share.code === a.code ? s.share : null;
      return { ...s, code: a.code, share, starting: false };
    }
    case "startFailed":
      if (a.cancelled) {
        return { ...s, ...noPrompts, starting: false, phase: "cancelled" };
      }
      return initialTransfer;
    case "reset":
      return initialTransfer;
  }
}
