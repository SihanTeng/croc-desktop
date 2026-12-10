import { describe, expect, it } from "vitest";
import { MAX_LOG_ENTRIES, mergeLogs } from "./logs";
import type { LogEntry } from "./api";

const entry = (id: string): LogEntry =>
  ({ id, time: new Date(0), level: "info", source: "test", message: id }) as LogEntry;

describe("mergeLogs", () => {
  it("dedupes entries present in both the snapshot and the live buffer", () => {
    const snapshot = [entry("1"), entry("2"), entry("3")];
    const buffered = [entry("3"), entry("4")];
    expect(mergeLogs(snapshot, buffered).map((e) => e.id)).toEqual(["1", "2", "3", "4"]);
  });

  it("keeps the existing array when nothing is new", () => {
    const list = [entry("1")];
    expect(mergeLogs(list, [entry("1")])).toBe(list);
    expect(mergeLogs(list, [])).toBe(list);
  });

  it("dedupes within the incoming batch", () => {
    expect(mergeLogs([], [entry("a"), entry("a")]).map((e) => e.id)).toEqual(["a"]);
  });

  it("trims to the newest entries", () => {
    const many = Array.from({ length: MAX_LOG_ENTRIES + 5 }, (_, i) => entry(String(i)));
    const merged = mergeLogs([], many);
    expect(merged).toHaveLength(MAX_LOG_ENTRIES);
    expect(merged[0].id).toBe("5");
  });
});
