import type { LogEntry } from "./api";

// keep the client-side mirror the same size as the backend buffer
export const MAX_LOG_ENTRIES = 500;

/**
 * Append entries to a log list, skipping any whose id is already present
 * and keeping arrival order; trims to the newest MAX_LOG_ENTRIES.
 */
export function mergeLogs(existing: LogEntry[], incoming: LogEntry[]): LogEntry[] {
  if (incoming.length === 0) return existing;
  const seen = new Set(existing.map((e) => e.id));
  const added = incoming.filter((e) => {
    if (seen.has(e.id)) return false;
    seen.add(e.id);
    return true;
  });
  if (added.length === 0) return existing;
  return [...existing, ...added].slice(-MAX_LOG_ENTRIES);
}
