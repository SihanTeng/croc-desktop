import { useCallback, useEffect, useState } from "react";
import { App as Backend, HistoryItem, StoreReceipt, formatBytes, onEvent } from "../api";
import { FileRow } from "../components/FileRow";
import { formatExpiry } from "../components/CodeDisplay";
import { errMsg, warn } from "../errors";
import { useT } from "../i18n";
import { displayName } from "../text";

// file names rendered per entry before collapsing into "…and N more"
const MAX_SHOWN = 5;

export default function HistoryView() {
  const [items, setItems] = useState<HistoryItem[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const t = useT();

  const load = useCallback(() => {
    Backend.GetHistory()
      .then((h) => setItems(h ?? []))
      .catch((e) => {
        warn("loading history")(e);
        setItems([]);
      });
  }, []);

  useEffect(() => {
    load();
    // refresh when a transfer reaches any terminal state
    const offs = [
      onEvent("transfer:done", load),
      onEvent("transfer:error", load),
      onEvent<string>("transfer:state", (s) => {
        if (s === "cancelled") load();
      }),
    ];
    return () => offs.forEach((off) => off());
  }, [load]);

  const clear = async () => {
    setError(null);
    try {
      await Backend.ClearHistory();
    } catch (e) {
      setError(errMsg(e));
    }
    load();
  };

  return (
    <div className="view">
      <StoredUploads />
      <div className="history-head">
        <h2 className="view-title">{t("history.title")}</h2>
        {items && items.length > 0 && (
          <button className="btn btn-ghost btn-sm" onClick={clear}>
            {t("history.clear")}
          </button>
        )}
      </div>
      {error && <p className="error-text">{error}</p>}
      {items === null ? (
        <p className="hint">{t("common.loading")}</p>
      ) : items.length === 0 ? (
        <p className="hint">{t("history.empty")}</p>
      ) : (
        <ul className="history-list">
          {items.map((item) => (
            <HistoryRow key={item.id} item={item} />
          ))}
        </ul>
      )}
    </div>
  );
}

function HistoryRow({ item }: { item: HistoryItem }) {
  const t = useT();
  // GetHistory decodes time into a Date; event payloads carry the RFC 3339 string
  const time = new Date(item.time);
  const valid = !isNaN(time.getTime());
  const when = valid
    ? time.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" })
    : "";
  const extra = (item.totalFiles ?? 0) - Math.min(item.files?.length ?? 0, MAX_SHOWN);
  return (
    <li className="history-item">
      <div className="history-top">
        <span className={`history-arrow history-arrow-${item.direction}`}>
          {item.direction === "send" ? "↑" : "↓"}
        </span>
        <span className="history-verb">
          {item.direction === "send" ? t("history.sent") : t("history.received")}
        </span>
        {item.isText ? (
          <span className="history-size">{t("history.text")}</span>
        ) : (
          item.totalSize != null &&
          item.totalSize > 0 && <span className="history-size">{formatBytes(item.totalSize)}</span>
        )}
        <span className={`history-status history-status-${item.status}`}>
          {t(`history.status.${item.status}`)}
        </span>
        <time className="history-time" dateTime={valid ? time.toISOString() : undefined}>
          {when}
        </time>
      </div>
      {item.error && <p className="error-text">{item.error}</p>}
      {item.isText && item.text && <pre className="received-text history-text">{item.text}</pre>}
      {item.files && item.files.length > 0 && (
        <div className="file-list history-files file-rows">
          {item.files.slice(0, MAX_SHOWN).map((f, i) => (
            <FileRow key={i} name={f.name} path={f.path} size={f.size} />
          ))}
          {extra > 0 && <div className="file-more">{t("history.andMore", { n: extra })}</div>}
        </div>
      )}
      {item.dir && item.status === "completed" && (
        <p className="hint break-all">{t("receive.savedTo", { dir: displayName(item.dir) })}</p>
      )}
    </li>
  );
}

// StoredUploads lists this machine's stored uploads that can still be revoked.
// Receipts are shared with the croc CLI, so uploads from either appear here.
function StoredUploads() {
  const t = useT();
  const [items, setItems] = useState<StoreReceipt[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);

  const load = useCallback(() => {
    Backend.GetStoredTransfers()
      .then((r) => setItems(r ?? []))
      .catch((e) => {
        warn("loading stored uploads")(e);
        setItems([]);
      });
  }, []);

  useEffect(() => {
    load();
    const offs = [onEvent("transfer:stored", load), onEvent("transfer:done", load)];
    return () => offs.forEach((off) => off());
  }, [load]);

  const revoke = async (id: string) => {
    setError(null);
    setBusy(id);
    try {
      await Backend.RevokeStoredTransfer(id);
      load();
    } catch (e) {
      setError(errMsg(e));
    } finally {
      setBusy(null);
    }
  };

  if (items.length === 0) return null;
  return (
    <section className="settings-section" aria-labelledby="stored-uploads">
      <h3 id="stored-uploads" className="settings-section-title">
        {t("stored.listTitle")}
      </h3>
      <ul className="history-list">
        {items.map((r) => (
          <li key={r.id} className="stored-row">
            <span className="stored-meta">
              <code>{r.id.slice(0, 12)}</code>
              <span className="hint">
                {r.origin} · {t("stored.expires", { date: formatExpiry(r.expiresAt) })}
              </span>
            </span>
            <button
              className="btn btn-ghost btn-sm"
              disabled={busy === r.id}
              onClick={() => revoke(r.id)}
            >
              {t("stored.revoke")}
            </button>
          </li>
        ))}
      </ul>
      {error && <p className="error-text">{error}</p>}
    </section>
  );
}
