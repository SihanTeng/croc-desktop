import { describe, expect, it } from "vitest";
import { TransferData, initialTransfer, transferReducer } from "./transferState";
import type { ProgressPayload } from "./api";

const progress = (over: Partial<ProgressPayload> = {}): ProgressPayload => ({
  filename: "a.bin",
  bytesDone: 10,
  bytesTotal: 100,
  filesDone: 0,
  filesTotal: 1,
  ...over,
});

function begun(): TransferData {
  return transferReducer(initialTransfer, { type: "begin", direction: "receive" });
}

describe("transferReducer", () => {
  it("begin shows the connecting state before the start call settles", () => {
    const s = begun();
    expect(s.phase).toBe("connecting");
    expect(s.starting).toBe(true);
    expect(s.direction).toBe("receive");
  });

  it("begin drops leftovers of the previous transfer", () => {
    let s = transferReducer(begun(), { type: "done", result: { isText: true, text: "x" } });
    s = transferReducer(s, { type: "begin", direction: "send" });
    expect(s.result).toBeNull();
    expect(s.phase).toBe("connecting");
  });

  it("started keeps prompts that arrived before the start call resolved", () => {
    let s = begun();
    const accept = { files: [], totalSize: 1, totalFolders: 0, senderId: "x", isText: false };
    s = transferReducer(s, { type: "accept", payload: accept });
    s = transferReducer(s, { type: "sas", payload: { words: ["a", "b"] } });
    s = transferReducer(s, { type: "started", code: "" });
    expect(s.accept).toBe(accept);
    expect(s.sas).toEqual({ words: ["a", "b"] });
    expect(s.starting).toBe(false);
  });

  it("started keeps a terminal phase that arrived first", () => {
    let s = transferReducer(begun(), { type: "error", error: "boom" });
    s = transferReducer(s, { type: "started", code: "" });
    expect(s.phase).toBe("error");
    expect(s.error).toBe("boom");

    s = transferReducer(begun(), { type: "done", result: { isText: false } });
    s = transferReducer(s, { type: "started", code: "" });
    expect(s.phase).toBe("done");
  });

  it("started keeps a live phase and the matching share info", () => {
    let s = transferReducer(begun(), { type: "state", state: "waiting" });
    s = transferReducer(s, {
      type: "share",
      share: { code: "1234-abc", command: "croc 1234-abc" },
    });
    s = transferReducer(s, { type: "started", code: "1234-abc" });
    expect(s.phase).toBe("waiting");
    expect(s.code).toBe("1234-abc");
    expect(s.share?.command).toBe("croc 1234-abc");
  });

  it("startFailed rolls back to idle, or shows cancelled after a user cancel", () => {
    expect(transferReducer(begun(), { type: "startFailed", cancelled: false })).toEqual(
      initialTransfer
    );
    const c = transferReducer(begun(), { type: "startFailed", cancelled: true });
    expect(c.phase).toBe("cancelled");
    expect(c.starting).toBe(false);
  });

  it("ignores progress when no transfer is live", () => {
    expect(
      transferReducer(initialTransfer, { type: "progress", progress: progress(), at: 1 })
    ).toBe(initialTransfer);
    for (const end of [
      { type: "done", result: { isText: false } },
      { type: "error", error: "x" },
      { type: "state", state: "cancelled" },
    ] as const) {
      const s = transferReducer(begun(), end);
      expect(transferReducer(s, { type: "progress", progress: progress(), at: 1 })).toBe(s);
    }
  });

  it("never moves bytesDone backwards within one file", () => {
    let s = transferReducer(begun(), {
      type: "progress",
      progress: progress({ bytesDone: 50 }),
      at: 1,
    });
    s = transferReducer(s, { type: "progress", progress: progress({ bytesDone: 40 }), at: 2 });
    expect(s.progress?.bytesDone).toBe(50);
    expect(s.lastProgressAt).toBe(2);
    // a new file starts from zero
    s = transferReducer(s, {
      type: "progress",
      progress: progress({ filename: "b.bin", bytesDone: 5, filesDone: 1 }),
      at: 3,
    });
    expect(s.progress?.bytesDone).toBe(5);
  });

  it("late state events do not revive a finished transfer", () => {
    const s = transferReducer(begun(), { type: "done", result: { isText: false } });
    expect(transferReducer(s, { type: "state", state: "transferring" })).toBe(s);
  });

  it("terminal events clear open prompts", () => {
    let s = transferReducer(begun(), { type: "overwrite", payload: { path: "/x", resumePct: 10 } });
    s = transferReducer(s, { type: "state", state: "cancelled" });
    expect(s.overwrite).toBeNull();
    expect(s.phase).toBe("cancelled");
  });
});
