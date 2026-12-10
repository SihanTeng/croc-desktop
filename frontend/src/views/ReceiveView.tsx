import { useCallback, useEffect, useRef, useState } from "react";
import { App as Backend, copyToClipboard } from "../api";
import { TransferModel } from "../useTransfer";
import { isFinished, isLive } from "../transferState";
import { errMsg, warn } from "../errors";
import { setSavedCodes, useSettings } from "../settingsStore";
import { useT } from "../i18n";
import { displayName } from "../text";
import { FileRow } from "../components/FileRow";
import CameraScan from "../components/CameraScan";
import { StatusCard } from "./SendView";

export default function ReceiveView({ transfer }: { transfer: TransferModel }) {
  const [code, setCode] = useState("");
  // a folder the user picked or typed in this session; otherwise the
  // download folder follows Settings
  const [chosenDir, setChosenDir] = useState<string | null>(null);
  const [defaultDir, setDefaultDir] = useState("");
  // the folder the current/last transfer was started with
  const [usedDir, setUsedDir] = useState("");
  const [startError, setStartError] = useState<string | null>(null);
  const [codesError, setCodesError] = useState<string | null>(null);
  const [copied, setCopied] = useState<boolean | null>(null);
  const [imgMsg, setImgMsg] = useState<{ kind: "ok" | "err"; text: string } | null>(null);
  const [imgBusy, setImgBusy] = useState(false);
  const [cameraOpen, setCameraOpen] = useState(false);
  const settings = useSettings();
  const viewRef = useRef<HTMLDivElement>(null);
  const t = useT();

  const active = transfer.direction === "receive" && transfer.phase !== "idle";
  const busy = transfer.starting || isLive(transfer.phase);

  useEffect(() => {
    Backend.GetDefaultDownloadDir().then(setDefaultDir).catch(warn("default download folder"));
  }, []);

  const outDir = chosenDir ?? (settings?.downloadDir || defaultDir);
  const savedCodes = settings?.savedCodes ?? [];

  const saveCode = async () => {
    const c = code.trim();
    if (c.length < 6 || savedCodes.some((x) => x.code === c)) return;
    setCodesError(null);
    try {
      await setSavedCodes([...savedCodes, { name: c, code: c }]);
    } catch (e) {
      setCodesError(errMsg(e));
    }
  };

  const removeCode = async (c: string) => {
    setCodesError(null);
    try {
      await setSavedCodes(savedCodes.filter((x) => x.code !== c));
    } catch (e) {
      setCodesError(errMsg(e));
    }
  };

  const decodeImage = useCallback(
    async (data: string) => {
      setImgBusy(true);
      setImgMsg(null);
      try {
        const decoded = await Backend.DecodeCodeFromBase64(data);
        setCode(decoded);
        setImgMsg({ kind: "ok", text: t("receive.codeRead") });
      } catch (e) {
        setImgMsg({ kind: "err", text: errMsg(e) });
      } finally {
        setImgBusy(false);
      }
    },
    [t]
  );

  // Paste a screenshot of the sender's QR code anywhere in the app — the
  // code is extracted in the background; the image itself is never shown.
  useEffect(() => {
    const onPaste = (e: ClipboardEvent) => {
      if (!viewRef.current || viewRef.current.offsetParent === null) return;
      const items = e.clipboardData?.items;
      if (!items) return;
      for (const item of items) {
        if (item.kind === "file" && item.type.startsWith("image/")) {
          const file = item.getAsFile();
          if (!file) continue;
          const reader = new FileReader();
          reader.onload = () => decodeImage(String(reader.result));
          reader.readAsDataURL(file);
          e.preventDefault();
          break;
        }
      }
    };
    window.addEventListener("paste", onPaste);
    return () => window.removeEventListener("paste", onPaste);
  }, [decodeImage]);

  const chooseImage = async () => {
    setImgMsg(null);
    try {
      const path = await Backend.PickImage();
      if (!path) return;
      setImgBusy(true);
      try {
        const decoded = await Backend.DecodeCodeFromFile(path);
        setCode(decoded);
        setImgMsg({ kind: "ok", text: t("receive.codeRead") });
      } finally {
        setImgBusy(false);
      }
    } catch (e) {
      setImgMsg({ kind: "err", text: errMsg(e) });
    }
  };

  const onCameraCode = async (raw: string) => {
    setCameraOpen(false);
    setImgMsg(null);
    try {
      // QR text may be a bare code or a full "croc …" / link — normalize
      const normalized = await Backend.NormalizeCode(raw);
      setCode(normalized);
      setImgMsg({ kind: "ok", text: t("receive.codeRead") });
    } catch {
      setCode(raw.trim());
      setImgMsg({ kind: "ok", text: t("receive.codeRead") });
    }
  };

  const browse = async () => {
    try {
      const dir = await Backend.PickDirectory();
      if (dir) setChosenDir(dir);
    } catch (e) {
      setStartError(errMsg(e));
    }
  };

  const start = async () => {
    if (busy) return;
    setStartError(null);
    const dir = outDir;
    setUsedDir(dir);
    const outcome = await transfer.run("receive", async (isCancelled) => {
      // accept anything pasteable: bare code, "croc <code>", "CROC_SECRET=…",
      // or a share link carrying the code
      const normalized = await Backend.NormalizeCode(code);
      if (normalized !== code.trim()) setCode(normalized);
      if (isCancelled()) throw new Error("cancelled");
      await Backend.StartReceive(normalized, dir);
      return "";
    });
    if (!outcome.ok && !outcome.cancelled) setStartError(outcome.error);
  };

  const copyText = async () => {
    if (transfer.result?.text) {
      setCopied(await copyToClipboard(transfer.result.text));
      setTimeout(() => setCopied(null), 1500);
    }
  };

  if (active) {
    const doneContent =
      transfer.phase === "done" ? (
        transfer.result?.isText ? (
          <div>
            <p className="status status-ok">{t("receive.textReceived")}</p>
            <pre className="received-text">{transfer.result.text}</pre>
            <div className="btn-row">
              <button className="btn btn-ghost btn-sm" onClick={copyText}>
                {copied === null
                  ? t("receive.copyText")
                  : copied
                    ? t("common.copied")
                    : t("common.copyFailed")}
              </button>
            </div>
          </div>
        ) : (
          <div>
            <p className="status status-ok">{t("status.complete")}</p>
            <p className="hint break-all">
              {t("receive.savedTo", { dir: displayName(usedDir || outDir) })}
            </p>
            {transfer.result?.files && transfer.result.files.length > 0 && (
              <div className="recv-files file-rows">
                {transfer.result.files.map((f) => (
                  <FileRow key={f.path} name={f.name} path={f.path} size={f.size} />
                ))}
              </div>
            )}
          </div>
        )
      ) : undefined;

    return (
      <div className="view">
        <h2 className="view-title">{t("receive.title")}</h2>
        <StatusCard transfer={transfer} onCancel={transfer.cancel} doneContent={doneContent} />
        {startError && <p className="error-text">{startError}</p>}
        {isFinished(transfer.phase) && (
          <button className="btn btn-primary" onClick={transfer.reset}>
            {t("receive.another")}
          </button>
        )}
      </div>
    );
  }

  return (
    <div className="view" ref={viewRef}>
      <h2 className="view-title">{t("receive.title")}</h2>
      <label className="field">
        <span className="field-label">{t("receive.codeLabel")}</span>
        <input
          className="input code-input"
          placeholder={t("receive.codePlaceholder")}
          value={code}
          onChange={(e) => setCode(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && code.trim().length >= 6) start();
          }}
          autoFocus
        />
      </label>

      <div className="saved-row">
        <button
          className="btn btn-ghost btn-sm"
          disabled={code.trim().length < 6 || savedCodes.some((x) => x.code === code.trim())}
          onClick={saveCode}
          title={t("receive.saveCodeTitle")}
        >
          {t("receive.saveCode")}
        </button>
        {savedCodes.length > 0 && (
          <div className="chips">
            {savedCodes.map((sc) => (
              <span className="chip" key={sc.code}>
                <button className="chip-pick" title={sc.code} onClick={() => setCode(sc.code)}>
                  {sc.name}
                </button>
                <button
                  className="chip-x"
                  onClick={() => removeCode(sc.code)}
                  aria-label={t("receive.removeCode", { name: sc.name })}
                >
                  ✕
                </button>
              </span>
            ))}
          </div>
        )}
      </div>
      {codesError && <p className="error-text">{codesError}</p>}

      <div className="qr-row">
        <span className="hint">{t("receive.qrHint")}</span>
        <div className="btn-row qr-actions">
          <button
            type="button"
            className="btn btn-ghost btn-sm"
            onClick={() => {
              setImgMsg(null);
              setCameraOpen(true);
            }}
            disabled={imgBusy}
          >
            {t("receive.scanCamera")}
          </button>
          <button
            type="button"
            className="btn btn-ghost btn-sm"
            onClick={chooseImage}
            disabled={imgBusy}
          >
            {imgBusy ? t("receive.reading") : t("receive.chooseImage")}
          </button>
        </div>
      </div>
      {imgMsg && (
        <p className={imgMsg.kind === "err" ? "error-text" : "hint qr-hint"}>{imgMsg.text}</p>
      )}

      {cameraOpen && <CameraScan onCode={onCameraCode} onClose={() => setCameraOpen(false)} />}

      <label className="field">
        <span className="field-label">{t("receive.saveTo")}</span>
        <div className="input-row">
          <input className="input" value={outDir} onChange={(e) => setChosenDir(e.target.value)} />
          <button className="btn btn-ghost" onClick={browse}>
            {t("common.browse")}
          </button>
        </div>
      </label>

      {startError && <p className="error-text">{startError}</p>}
      {busy && <p className="hint">{t("common.transferRunning")}</p>}

      <button
        className="btn btn-primary btn-lg"
        disabled={busy || code.trim().length < 6}
        onClick={start}
      >
        {t("receive.receive")}
      </button>
    </div>
  );
}
