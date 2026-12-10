import { useEffect, useRef, useState } from "react";
import { App as Backend, PathInfo, onEvent } from "../api";
import { TransferModel } from "../useTransfer";
import { isFinished, isLive } from "../transferState";
import { errMsg, warn } from "../errors";
import { useT } from "../i18n";
import DropZone from "../components/DropZone";
import CodeDisplay, { StoredDisplay } from "../components/CodeDisplay";
import ProgressBar from "../components/ProgressBar";
import { FileRow } from "../components/FileRow";

export default function SendView({
  transfer,
  visible,
}: {
  transfer: TransferModel;
  /** the Send tab is the one on screen */
  visible: boolean;
}) {
  const [mode, setMode] = useState<"files" | "text">("files");
  // stored: upload an encrypted copy for later download (croc send --store)
  const [stored, setStored] = useState(false);
  const [sentStored, setSentStored] = useState(false);
  const [customCode, setCustomCode] = useState("");
  const [paths, setPaths] = useState<string[]>([]);
  const [text, setText] = useState("");
  const [startError, setStartError] = useState<string | null>(null);
  const t = useT();

  const active = transfer.direction === "send" && transfer.phase !== "idle";
  const busy = transfer.starting || isLive(transfer.phase);

  const addPaths = (added: string[]) =>
    setPaths((p) => Array.from(new Set([...p, ...added.filter(Boolean)])));

  // Native file drops arrive as paths from the backend. They only count when
  // the Send form is what the user is looking at: not from another tab, and
  // not while a transfer runs (the list would silently change underneath).
  const acceptsDrops = visible && !active && !busy;
  const acceptsDropsRef = useRef(acceptsDrops);
  useEffect(() => {
    acceptsDropsRef.current = acceptsDrops;
  }, [acceptsDrops]);
  useEffect(() => {
    return onEvent<string[]>("files:dropped", (dropped) => {
      if (!acceptsDropsRef.current || !dropped?.length) return;
      setMode("files");
      setPaths((p) => Array.from(new Set([...p, ...dropped.filter(Boolean)])));
    });
  }, []);

  const addFiles = async () => {
    try {
      const picked = await Backend.PickFiles();
      if (picked?.length) addPaths(picked);
    } catch (e) {
      setStartError(errMsg(e));
    }
  };
  const addFolder = async () => {
    try {
      const dir = await Backend.PickDirectory();
      if (dir) addPaths([dir]);
    } catch (e) {
      setStartError(errMsg(e));
    }
  };
  const removePath = (path: string) => setPaths((p) => p.filter((x) => x !== path));

  // folder icons and sizes (for preview limits) of the picked paths
  const [info, setInfo] = useState<Map<string, PathInfo>>(new Map());
  useEffect(() => {
    if (paths.length === 0) return;
    let live = true;
    Backend.StatPaths(paths)
      .then((list) => live && setInfo(new Map((list ?? []).map((i) => [i.path, i]))))
      .catch(warn("stat paths"));
    return () => {
      live = false;
    };
  }, [paths]);

  const storing = mode === "files" && stored;
  const code = customCode.trim();
  const codeTooShort = !storing && code !== "" && code.length < 6;

  const start = async () => {
    if (busy) return;
    setStartError(null);
    const asStored = storing;
    setSentStored(asStored);
    const outcome = await transfer.run("send", async () => {
      if (asStored) {
        await Backend.StartStoredSend(paths);
        return "";
      }
      return mode === "files"
        ? Backend.StartSendWithCode(paths, code)
        : Backend.StartSendTextWithCode(text, code);
    });
    if (!outcome.ok) {
      if (!outcome.cancelled) setStartError(outcome.error);
      return;
    }
    if (!asStored && outcome.code) {
      // the share event usually arrives first; fetch it if it did not
      Backend.GetShareInfo()
        .then((share) => share && share.code === outcome.code && transfer.setShare(share))
        .catch(warn("share info"));
    }
  };

  const startOver = () => {
    transfer.reset();
    setPaths([]);
    setText("");
    setStartError(null);
  };

  if (active) {
    const finished = isFinished(transfer.phase);
    return (
      <div className="view">
        <h2 className="view-title">{t("send.title")}</h2>
        {sentStored
          ? transfer.stored && <StoredDisplay stored={transfer.stored} />
          : transfer.code && <CodeDisplay code={transfer.code} share={transfer.share} />}
        <StatusCard
          transfer={transfer}
          onCancel={transfer.cancel}
          doneContent={
            sentStored ? <p className="status status-ok">{t("stored.uploaded")}</p> : undefined
          }
        />
        {startError && <p className="error-text">{startError}</p>}
        {finished && (
          <div className="btn-row">
            <button className="btn btn-primary" onClick={startOver}>
              {t("send.another")}
            </button>
            {transfer.phase === "done" && (
              <button className="btn btn-ghost" disabled={busy} onClick={start}>
                {t(
                  sentStored
                    ? "stored.uploadAgain"
                    : mode === "files"
                      ? "send.sendAgainFiles"
                      : "send.sendAgainText"
                )}
              </button>
            )}
          </div>
        )}
      </div>
    );
  }

  return (
    <div className="view">
      <h2 className="view-title">{t("send.title")}</h2>
      <div className="segmented">
        <button
          className={mode === "files" ? "segment segment-active" : "segment"}
          onClick={() => setMode("files")}
        >
          {t("send.files")}
        </button>
        <button
          className={mode === "text" ? "segment segment-active" : "segment"}
          onClick={() => setMode("text")}
        >
          {t("send.text")}
        </button>
      </div>

      {mode === "files" ? (
        <>
          <DropZone>
            <div className="dropzone-inner">
              <svg
                className="dropzone-glyph"
                width="30"
                height="30"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                strokeWidth="1.5"
                strokeLinecap="round"
                strokeLinejoin="round"
                aria-hidden="true"
              >
                <path d="M12 3v12" />
                <path d="m7 10 5 5 5-5" />
                <path d="M4 19h16" />
              </svg>
              <p>{t("send.dropzone")}</p>
              <p className="hint">{t("send.or")}</p>
              <div className="btn-row">
                <button className="btn btn-ghost" onClick={addFiles}>
                  {t("send.chooseFiles")}
                </button>
                <button className="btn btn-ghost" onClick={addFolder}>
                  {t("send.chooseFolder")}
                </button>
              </div>
            </div>
          </DropZone>
          {paths.length > 0 && (
            <div className="file-list file-rows">
              {paths.map((p) => {
                const i = info.get(p);
                return (
                  <FileRow
                    key={p}
                    name={p}
                    path={p}
                    isDir={i?.isDir ?? false}
                    size={i && i.exists && !i.isDir ? i.size : undefined}
                    onRemove={() => removePath(p)}
                  />
                );
              })}
            </div>
          )}
        </>
      ) : (
        <>
          <textarea
            className="text-input"
            placeholder={t("send.textPlaceholder")}
            value={text}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && (e.ctrlKey || e.metaKey) && text.trim() && !codeTooShort) {
                start();
              }
            }}
            rows={6}
          />
          <p className="hint">{t("send.textLimit")}</p>
        </>
      )}

      {mode === "files" && (
        <label className="check">
          <input type="checkbox" checked={stored} onChange={(e) => setStored(e.target.checked)} />
          <span>{t("stored.toggle")}</span>
        </label>
      )}
      {storing ? (
        <p className="hint">{t("stored.hint")}</p>
      ) : (
        <label className="field">
          <span className="field-label">{t("send.customCode")}</span>
          <input
            className="input custom-code-input"
            placeholder={t("send.customCodePlaceholder")}
            value={customCode}
            onChange={(e) => setCustomCode(e.target.value)}
            spellCheck={false}
            autoComplete="off"
          />
        </label>
      )}
      {codeTooShort && <p className="error-text">{t("send.codeTooShort")}</p>}

      {startError && <p className="error-text">{startError}</p>}
      {busy && <p className="hint">{t("common.transferRunning")}</p>}

      <button
        className="btn btn-primary btn-lg"
        disabled={
          busy || codeTooShort || (mode === "files" ? paths.length === 0 : text.trim() === "")
        }
        onClick={start}
      >
        {storing ? t("stored.upload") : mode === "files" ? t("send.sendFiles") : t("send.sendText")}
      </button>
    </div>
  );
}

// StatusCard renders the state of an in-flight transfer (used by Send and
// Receive views).
export function StatusCard({
  transfer,
  onCancel,
  doneContent,
}: {
  transfer: TransferModel;
  onCancel: () => void;
  doneContent?: React.ReactNode;
}) {
  const t = useT();
  const cancellable = isLive(transfer.phase);

  // Re-evaluate the stall hint periodically; the interval callback (not
  // render) is where Date.now() may be read. The hint is tied to the
  // progress timestamp it was raised for, so new progress (or a new
  // transfer) clears it without another state update.
  const [stalledAt, setStalledAt] = useState<number | null>(null);
  useEffect(() => {
    if (transfer.phase !== "transferring" || transfer.lastProgressAt === null) return;
    const at = transfer.lastProgressAt;
    const id = setInterval(() => {
      if (Date.now() - at > 15000) setStalledAt(at);
    }, 5000);
    return () => clearInterval(id);
  }, [transfer.phase, transfer.lastProgressAt]);
  const stalled =
    transfer.phase === "transferring" &&
    stalledAt !== null &&
    stalledAt === transfer.lastProgressAt;

  const verifying =
    transfer.phase === "transferring" &&
    transfer.progress !== null &&
    transfer.progress.bytesTotal > 0 &&
    transfer.progress.bytesDone >= transfer.progress.bytesTotal;

  return (
    <div className="card">
      {transfer.phase === "connecting" && <p className="status pulse">{t("status.connecting")}</p>}
      {transfer.phase === "waiting" && (
        <p className="status pulse">
          {transfer.direction === "send" ? t("status.waitingSend") : t("status.waitingReceive")}
        </p>
      )}
      {transfer.phase === "transferring" &&
        (transfer.progress ? (
          <>
            <ProgressBar progress={transfer.progress} />
            {verifying && <p className="status pulse">{t("status.verifying")}</p>}
          </>
        ) : (
          <p className="status pulse">{t("status.transferring")}</p>
        ))}
      {transfer.phase === "transferring" && stalled && (
        <p className="hint">{verifying ? t("status.stallVerifying") : t("status.stall")}</p>
      )}
      {transfer.phase === "done" &&
        (doneContent ?? <p className="status status-ok">{t("status.complete")}</p>)}
      {transfer.phase === "error" && <p className="status status-err">{transfer.error}</p>}
      {transfer.phase === "cancelled" && <p className="status">{t("status.cancelled")}</p>}
      {cancellable && (
        <div className="btn-row">
          <button className="btn btn-ghost" onClick={onCancel}>
            {t("common.cancel")}
          </button>
        </div>
      )}
    </div>
  );
}
