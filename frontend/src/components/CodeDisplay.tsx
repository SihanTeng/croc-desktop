import { useEffect, useState } from "react";
import { App as Backend, ShareInfo, StoredResult, copyToClipboard } from "../api";
import { warn } from "../errors";
import { useT } from "../i18n";

// shellQuote mirrors croc's quoting of the code in its printed command.
export function shellQuote(s: string): string {
  if (s === "") return "''";
  if (/^[A-Za-z0-9@%+=:,./_-]+$/.test(s)) return s;
  return "'" + s.replace(/'/g, "'\\''") + "'";
}

function useQr(text: string): string {
  // keyed by text so a stale image never shows for a new link
  const [qr, setQr] = useState<{ text: string; png: string }>({ text: "", png: "" });
  useEffect(() => {
    let alive = true;
    if (text) {
      Backend.GetQrPng(text)
        .then((png) => alive && setQr({ text, png }))
        .catch(warn("QR code"));
    }
    return () => {
      alive = false;
    };
  }, [text]);
  return qr.text === text ? qr.png : "";
}

function CopyButton({ text, label }: { text: string; label: string }) {
  const t = useT();
  const [copied, setCopied] = useState<boolean | null>(null);
  const copy = async () => {
    setCopied(await copyToClipboard(text));
    setTimeout(() => setCopied(null), 1500);
  };
  return (
    <button className="btn btn-ghost-dark btn-sm" onClick={copy}>
      {copied === null ? label : copied ? t("code.copied") : t("common.copyFailed")}
    </button>
  );
}

// CodeDisplay shows what croc send prints for the recipient: the code, the
// receive command and, unless the transfer is DERP-only, the web link. The QR
// encodes the web link (croc send --qr) so a phone can open it directly.
export default function CodeDisplay({ code, share }: { code: string; share?: ShareInfo | null }) {
  const t = useT();
  const live = share && share.code === code ? share : null;
  const command = live?.command ?? `croc ${shellQuote(code)}`;
  const webUrl = live?.webUrl ?? "";
  const qr = useQr(webUrl || code);

  return (
    <div className="code-display">
      <div className="code-row">
        <code className="code-phrase">{code}</code>
        <div className="btn-row">
          <CopyButton text={code} label={t("code.copy")} />
          <CopyButton text={command} label={t("code.copyCommand")} />
          {webUrl && <CopyButton text={webUrl} label={t("code.copyLink")} />}
        </div>
      </div>
      <code className="code-command break-all">{command}</code>
      {qr && <img className="code-qr" src={`data:image/png;base64,${qr}`} alt={t("code.qrAlt")} />}
      <p className="hint">{webUrl ? t("code.hintLink") : t("code.hint")}</p>
    </div>
  );
}

export function formatExpiry(value: string | Date): string {
  const d = value instanceof Date ? value : new Date(value);
  return isNaN(d.getTime()) ? String(value) : d.toLocaleString();
}

// StoredDisplay shows a finished stored upload: a browser link anyone can
// open, and the token croc receives from (croc <token>).
export function StoredDisplay({ stored }: { stored: StoredResult }) {
  const t = useT();
  const qr = useQr(stored.browserUrl);
  return (
    <div className="code-display">
      <code className="code-link break-all">{stored.browserUrl}</code>
      <div className="btn-row">
        <CopyButton text={stored.browserUrl} label={t("code.copyLink")} />
        <CopyButton text={stored.token} label={t("stored.copyToken")} />
        <CopyButton text={`croc ${stored.token}`} label={t("code.copyCommand")} />
      </div>
      {qr && <img className="code-qr" src={`data:image/png;base64,${qr}`} alt={t("code.qrAlt")} />}
      <p className="hint">
        {t("stored.limits", {
          n: stored.downloads,
          date: formatExpiry(stored.expiresAt),
        })}
      </p>
    </div>
  );
}
