import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { App as Backend, LogEntry, onEvent } from "../api";
import { errMsg } from "../errors";
import { mergeLogs } from "../logs";
import { useT } from "../i18n";

// levelRank orders the levels; the filter keeps entries at or above it
const levelRank: Record<string, number> = { debug: 0, info: 1, warn: 2, error: 3 };

const filters = [
  { id: 0, labelKey: "logs.all" },
  { id: 1, labelKey: "logs.infoPlus" },
  { id: 2, labelKey: "logs.warnPlus" },
  { id: 3, labelKey: "logs.error" },
] as const;

// how close to the end (px) still counts as "at the bottom"
const BOTTOM_SLACK = 24;

export default function LogsView({ visible }: { visible: boolean }) {
  const [entries, setEntries] = useState<LogEntry[]>([]);
  const [error, setError] = useState<string | null>(null);
  const t = useT();
  const [minLevel, setMinLevel] = useState<number>(0);
  const listRef = useRef<HTMLDivElement>(null);
  // follow the tail only while the user has not scrolled up
  const atBottom = useRef(true);

  useEffect(() => {
    // Subscribe before taking the snapshot so nothing logged in between is
    // lost; entries that show up in both are merged by id.
    let buffered: LogEntry[] | null = [];
    const off = onEvent<LogEntry>("log:entry", (entry) => {
      if (!entry) return;
      if (buffered) buffered.push(entry);
      else setEntries((prev) => mergeLogs(prev, [entry]));
    });
    const flush = (snapshot: LogEntry[]) => {
      const pending = buffered ?? [];
      buffered = null;
      setEntries((prev) => mergeLogs(mergeLogs(prev, snapshot), pending));
    };
    Backend.GetLogs()
      .then((l) => flush(l ?? []))
      .catch((e) => {
        console.warn("loading logs:", errMsg(e));
        flush([]);
      });
    return off;
  }, []);

  const onScroll = () => {
    const el = listRef.current;
    if (el) atBottom.current = el.scrollHeight - el.scrollTop - el.clientHeight <= BOTTOM_SLACK;
  };

  // keep following the tail as entries stream in (and when the tab is shown)
  useLayoutEffect(() => {
    const el = listRef.current;
    if (el && visible && atBottom.current) el.scrollTop = el.scrollHeight;
  }, [entries, minLevel, visible]);

  const changeLevel = (level: number) => {
    atBottom.current = true;
    setMinLevel(level);
  };

  const clear = useCallback(async () => {
    setError(null);
    try {
      await Backend.ClearLogs();
      setEntries([]);
    } catch (e) {
      setError(errMsg(e));
    }
  }, []);

  const shown = entries.filter((e) => (levelRank[e.level] ?? 0) >= minLevel);

  return (
    <div className="view">
      <div className="logs-head">
        <h2 className="view-title">{t("logs.title")}</h2>
        <div className="logs-controls">
          <div className="segmented">
            {filters.map((f) => (
              <button
                key={f.id}
                className={minLevel === f.id ? "segment segment-active" : "segment"}
                onClick={() => changeLevel(f.id)}
              >
                {t(f.labelKey)}
              </button>
            ))}
          </div>
          {entries.length > 0 && (
            <button className="btn btn-ghost btn-sm" onClick={clear}>
              {t("logs.clear")}
            </button>
          )}
        </div>
      </div>
      {error && <p className="error-text">{error}</p>}
      {shown.length === 0 ? (
        <p className="hint">{entries.length === 0 ? t("logs.empty") : t("logs.nothingAtLevel")}</p>
      ) : (
        <div className="logs-list" ref={listRef} onScroll={onScroll}>
          {shown.map((e) => (
            <div className="log-row" key={e.id}>
              <span className="log-time">
                {new Date(e.time).toLocaleTimeString(undefined, { hour12: false })}
              </span>
              <span className={`log-level log-level-${e.level}`}>{e.level}</span>
              <span className="log-source">{e.source}</span>
              <span className="log-message">{e.message}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
