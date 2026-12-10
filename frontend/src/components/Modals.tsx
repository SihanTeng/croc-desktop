import { AcceptPayload, ConfirmPayload, OverwritePayload, SASPayload, formatBytes } from "../api";
import { Modal } from "./Modal";
import { FileTypeIcon } from "./FileRow";
import { useT } from "../i18n";
import { displayName } from "../text";

// Escape on any of these prompts gives the safe answer (decline, skip, the
// words differ, don't send), exactly as if that button had been pressed.

const MAX_LISTED = 8;

export function AcceptModal({
  payload,
  onRespond,
}: {
  payload: AcceptPayload;
  onRespond: (accept: boolean) => void;
}) {
  const t = useT();
  const extra = payload.files.length - MAX_LISTED;
  return (
    <Modal
      title={payload.isText ? t("modal.incomingText") : t("modal.incomingFiles")}
      onEscape={() => onRespond(false)}
      footer={
        <>
          <button className="btn btn-ghost" onClick={() => onRespond(false)}>
            {t("modal.decline")}
          </button>
          <button className="btn btn-primary" onClick={() => onRespond(true)}>
            {t("modal.accept")}
          </button>
        </>
      }
    >
      <p className="modal-sub">
        {t("modal.from")} <code>{displayName(payload.senderId) || t("modal.unknown")}</code>
        {payload.totalFolders > 0 &&
          ` · ${payload.totalFolders === 1 ? t("modal.folder") : t("modal.folders", { n: payload.totalFolders })}`}
        {" · "}
        {formatBytes(payload.totalSize)}
      </p>
      {!payload.isText && (
        <ul className="file-list modal-file-list">
          {payload.files.slice(0, MAX_LISTED).map((f, i) => (
            <li key={i}>
              <FileTypeIcon name={f.name} />
              <span className="file-name">
                {displayName(f.folder && f.folder !== "." ? `${f.folder}/${f.name}` : f.name)}
              </span>
              <span className="file-size">{formatBytes(f.size)}</span>
            </li>
          ))}
          {extra > 0 && <li className="file-more">{t("history.andMore", { n: extra })}</li>}
        </ul>
      )}
    </Modal>
  );
}

export function OverwriteModal({
  payload,
  onRespond,
}: {
  payload: OverwritePayload;
  onRespond: (overwrite: boolean) => void;
}) {
  const t = useT();
  const isResume = payload.resumePct < 99;
  return (
    <Modal
      title={isResume ? t("modal.resumeTitle") : t("modal.overwriteTitle")}
      onEscape={() => onRespond(false)}
      footer={
        <>
          <button className="btn btn-ghost" onClick={() => onRespond(false)}>
            {t("modal.skip")}
          </button>
          <button className="btn btn-primary" onClick={() => onRespond(true)}>
            {isResume ? t("modal.resume") : t("modal.overwrite")}
          </button>
        </>
      }
    >
      <p className="modal-sub break-all">{displayName(payload.path)}</p>
      {isResume && (
        <p className="modal-sub">
          {t("modal.percentPresent", { pct: payload.resumePct.toFixed(1) })}
        </p>
      )}
    </Modal>
  );
}

// croc --confirm: both people read their words to each other over a trusted
// channel; any mismatch means someone else is in the middle.
export function SASModal({
  payload,
  onRespond,
}: {
  payload: SASPayload;
  onRespond: (match: boolean) => void;
}) {
  const t = useT();
  return (
    <Modal
      title={t("modal.sasTitle")}
      onEscape={() => onRespond(false)}
      footer={
        <>
          <button className="btn btn-ghost" onClick={() => onRespond(false)}>
            {t("modal.sasMismatch")}
          </button>
          <button className="btn btn-primary" onClick={() => onRespond(true)}>
            {t("modal.sasMatch")}
          </button>
        </>
      }
    >
      <p className="sas-words">
        <code>{displayName(payload.words[0])}</code> <code>{displayName(payload.words[1])}</code>
      </p>
      <p className="modal-sub">{t("modal.sasHint")}</p>
    </Modal>
  );
}

// croc --ask: the sender approves the machine that entered the code.
export function ConfirmSendModal({
  payload,
  onRespond,
}: {
  payload: ConfirmPayload;
  onRespond: (send: boolean) => void;
}) {
  const t = useT();
  return (
    <Modal
      title={t("modal.askTitle")}
      onEscape={() => onRespond(false)}
      footer={
        <>
          <button className="btn btn-ghost" onClick={() => onRespond(false)}>
            {t("modal.decline")}
          </button>
          <button className="btn btn-primary" onClick={() => onRespond(true)}>
            {t("modal.askSend")}
          </button>
        </>
      }
    >
      <p className="modal-sub">
        {t("modal.askRecipient")}{" "}
        <code className="break-all">{displayName(payload.machineId) || t("modal.unknown")}</code>
      </p>
      <p className="modal-sub">{t("modal.askHint")}</p>
    </Modal>
  );
}
