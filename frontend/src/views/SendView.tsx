import { useEffect, useState } from "react";
import { App as Backend, onEvent } from "../api";
import { TransferModel } from "../useTransfer";
import { useT } from "../i18n";
import DropZone from "../components/DropZone";
import CodeDisplay, { StoredDisplay } from "../components/CodeDisplay";
import ProgressBar from "../components/ProgressBar";
import { FileRow } from "../components/FileRow";

function errMsg(e: unknown): string {
  if (e instanceof Error) return e.message;
  return String(e);
}

export default function SendView({ transfer }: { transfer: TransferModel }) {
  const [mode, setMode] = useState<"files" | "text">("files");
  // stored: upload an encrypted copy for later download (croc send --store)
  const [stored, setStored] = useState(false);
  const [sentStored, setSentStored] = useState(false);
  const [customCode, setCustomCode] = useState("");
  const [paths, setPaths] = useState<string[]>([]);
  const [text, setText] = useState("");
  const [startError, setStartError] = useState<string | null>(null);
  const [starting, setStarting] = useState(false);
  const t = useT();

  const active = transfer.direction === "send" && transfer.phase !== "idle";

  // native file drops arrive as paths from the backend
  useEffect(() => {
    return onEvent<string[]>("files:dropped", (dropped) => {
      setPaths((p) => Array.from(new Set([...p, ...dropped])));
    });
  }, []);

  const addFiles = async () => {
    const picked = await Backend.PickFiles();
    if (picked?.length) setPaths((p) => Array.from(new Set([...p, ...picked])));
  };
  const addFolder = async () => {
    const dir = await Backend.PickDirectory();
    if (dir) setPaths((p) => (p.includes(dir) ? p : [...p, dir]));
  };
  const removePath = (path: string) => setPaths((p) => p.filter((x) => x !== path));

  // folder icons: resolve which picked paths are directories
  const [dirSet, setDirSet] = useState<Set<string>>(new Set());
  useEffect(() => {
    let live = true;
    Backend.PathsIsDir(paths)
      .then((dirs) => live && setDirSet(new Set(dirs)))
      .catch(() => {});
    return () => {
      live = false;
    };
  }, [paths]);

  const storing = mode === "files" && stored;
  const code = customCode.trim();
  const codeTooShort = !storing && code !== "" && code.length < 6;

  const start = async () => {
    setStartError(null);
    setStarting(true);
    try {
      if (storing) {
        await Backend.StartStoredSend(paths);
        setSentStored(true);
        transfer.begin("send", "");
        return;
      }
      setSentStored(false);
      const started =
        mode === "files"
          ? await Backend.StartSendWithCode(paths, code)
          : await Backend.StartSendTextWithCode(text, code);
      transfer.begin("send", started);
      // the share event usually arrives first; fetch it if it did not
      Backend.GetShareInfo()
        .then((info) => info && info.code === started && transfer.setShare(info))
        .catch(() => {});
    } catch (e) {
      setStartError(errMsg(e));
    } finally {
      setStarting(false);
    }
  };

  const startOver = () => {
    transfer.reset();
    setPaths([]);
    setText("");
    setStartError(null);
  };

  if (active) {
    return (
      <div className="view">
        <h2 className="view-title">{t("send.title")}</h2>
        {sentStored ? (
          transfer.stored && <StoredDisplay stored={transfer.stored} />
        ) : (
          <CodeDisplay code={transfer.code} share={transfer.share} />
        )}
        <StatusCard
          transfer={transfer}
          onCancel={() => Backend.CancelTransfer()}
          doneContent={
            sentStored ? <p className="status status-ok">{t("stored.uploaded")}</p> : undefined
          }
        />
        {(transfer.phase === "done" ||
          transfer.phase === "error" ||
          transfer.phase === "cancelled") && (
          <div className="btn-row">
            <button className="btn btn-primary" onClick={startOver}>
              {t("send.another")}
            </button>
            {transfer.phase === "done" && (
              <button className="btn btn-ghost" disabled={starting} onClick={start}>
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
              {paths.map((p) => (
                <FileRow
                  key={p}
                  name={p}
                  path={p}
                  isDir={dirSet.has(p)}
                  onRemove={() => removePath(p)}
                />
              ))}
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
            onKeyDown={(e) =>
              e.key === "Enter" && (e.ctrlKey || e.metaKey) && text.trim() && start()
            }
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

      <button
        className="btn btn-primary btn-lg"
        disabled={
          starting || codeTooShort || (mode === "files" ? paths.length === 0 : text.trim() === "")
        }
        onClick={start}
      >
        {starting
          ? t("send.starting")
          : storing
            ? t("stored.upload")
            : mode === "files"
              ? t("send.sendFiles")
              : t("send.sendText")}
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
  const cancellable =
    transfer.phase === "connecting" ||
    transfer.phase === "waiting" ||
    transfer.phase === "transferring";

  // re-evaluate the stall hint periodically; the interval callback (not
  // render) is where Date.now() may be read
  const [stalled, setStalled] = useState(false);
  useEffect(() => {
    if (transfer.phase !== "transferring" || transfer.lastProgressAt === null) return;
    const at = transfer.lastProgressAt;
    const t = setInterval(() => setStalled(Date.now() - at > 15000), 5000);
    return () => clearInterval(t);
  }, [transfer.phase, transfer.lastProgressAt]);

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
