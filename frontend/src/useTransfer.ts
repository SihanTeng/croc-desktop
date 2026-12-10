import { useCallback, useEffect, useReducer, useRef } from "react";
import {
  AcceptPayload,
  App as Backend,
  ConfirmPayload,
  DonePayload,
  OverwritePayload,
  ProgressPayload,
  SASPayload,
  ShareInfo,
  StoredResult,
  TransferStateName,
  onEvent,
} from "./api";
import { errMsg, warn } from "./errors";
import { t as t_ } from "./i18n";
import { Direction, TransferData, initialTransfer, isLive, transferReducer } from "./transferState";

export type { Direction, Phase } from "./transferState";

export type StartOutcome =
  { ok: true; code: string } | { ok: false; cancelled: boolean; error: string };

export interface TransferModel extends TransferData {
  /**
   * Start a transfer: shows the connecting state (with Cancel) at once, then
   * awaits start(). start receives isCancelled so it can stop before the
   * backend call when the user already cancelled. Never rejects.
   */
  run: (
    direction: Direction,
    start: (isCancelled: () => boolean) => Promise<string>
  ) => Promise<StartOutcome>;
  /** cancel the running (or still starting) transfer */
  cancel: () => void;
  clearAccept: () => void;
  clearOverwrite: () => void;
  clearSas: () => void;
  clearConfirm: () => void;
  setShare: (share: ShareInfo | null) => void;
  reset: () => void;
}

// useTransfer subscribes to the backend transfer events once, at the app
// root. Only one transfer can run at a time, so this is a single global
// model shared by the Send and Receive views.
export function useTransfer(): TransferModel {
  const [t, dispatch] = useReducer(transferReducer, initialTransfer);
  const cancelRequested = useRef(false);
  // whether a transfer is starting or running, for run()'s guard
  const busy = useRef(false);
  useEffect(() => {
    busy.current = t.starting || isLive(t.phase);
  }, [t.starting, t.phase]);

  useEffect(() => {
    const offs = [
      onEvent<TransferStateName>("transfer:state", (state) => dispatch({ type: "state", state })),
      onEvent<ProgressPayload>("transfer:progress", (progress) =>
        dispatch({ type: "progress", progress, at: Date.now() })
      ),
      onEvent<AcceptPayload>("transfer:accept", (payload) => dispatch({ type: "accept", payload })),
      onEvent<OverwritePayload>("transfer:overwrite", (payload) =>
        dispatch({ type: "overwrite", payload })
      ),
      onEvent<SASPayload>("transfer:sas", (payload) => dispatch({ type: "sas", payload })),
      onEvent<ConfirmPayload>("transfer:confirm", (payload) =>
        dispatch({ type: "confirm", payload })
      ),
      onEvent<ShareInfo>("transfer:share", (share) => dispatch({ type: "share", share })),
      onEvent<StoredResult>("transfer:stored", (stored) => dispatch({ type: "stored", stored })),
      onEvent<DonePayload>("transfer:done", (result) => dispatch({ type: "done", result })),
      onEvent<string>("transfer:error", (error) => dispatch({ type: "error", error })),
    ];
    return () => offs.forEach((off) => off());
  }, []);

  const cancel = useCallback(() => {
    cancelRequested.current = true;
    Backend.CancelTransfer().catch(warn("cancel transfer"));
  }, []);

  const run = useCallback<TransferModel["run"]>(async (direction, start) => {
    // one transfer at a time: starting another would clobber this model
    if (busy.current) {
      return { ok: false, cancelled: false, error: t_("common.transferRunning") };
    }
    busy.current = true;
    cancelRequested.current = false;
    dispatch({ type: "begin", direction });
    try {
      const code = await start(() => cancelRequested.current);
      dispatch({ type: "started", code });
      // a cancel that came before the backend had a transfer context was a
      // no-op there; repeat it now that the transfer exists
      if (cancelRequested.current) {
        Backend.CancelTransfer().catch(warn("cancel transfer"));
      }
      return { ok: true, code };
    } catch (e) {
      const cancelled = cancelRequested.current;
      dispatch({ type: "startFailed", cancelled });
      return { ok: false, cancelled, error: errMsg(e) };
    }
  }, []);

  const clearAccept = useCallback(() => dispatch({ type: "accept", payload: null }), []);
  const clearOverwrite = useCallback(() => dispatch({ type: "overwrite", payload: null }), []);
  const clearSas = useCallback(() => dispatch({ type: "sas", payload: null }), []);
  const clearConfirm = useCallback(() => dispatch({ type: "confirm", payload: null }), []);
  const setShare = useCallback((share: ShareInfo | null) => dispatch({ type: "share", share }), []);
  const reset = useCallback(() => dispatch({ type: "reset" }), []);

  return {
    ...t,
    run,
    cancel,
    clearAccept,
    clearOverwrite,
    clearSas,
    clearConfirm,
    setShare,
    reset,
  };
}
