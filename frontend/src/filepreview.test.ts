import { describe, expect, it } from "vitest";
import { decodeDataUrlText, previewFor, previewKind, previewLimits } from "./filepreview";

describe("previewKind", () => {
  it("maps media extensions to their kind", () => {
    expect(previewKind("photo.PNG")).toBe("image");
    expect(previewKind("clip.mp4")).toBe("video");
    expect(previewKind("song.flac")).toBe("audio");
    expect(previewKind("notes.md")).toBe("text");
  });

  it("uses the last extension and ignores case", () => {
    expect(previewKind("archive.tar.gz")).toBeNull();
    expect(previewKind("IMG_0001.JPEG")).toBe("image");
  });

  it("returns null for unknown or missing extensions", () => {
    expect(previewKind("setup.exe")).toBeNull();
    expect(previewKind("Makefile")).toBeNull();
  });

  it("handles names in folders", () => {
    expect(previewKind("docs/report.txt")).toBe("text");
  });
});

describe("decodeDataUrlText", () => {
  it("decodes base64 data URLs", () => {
    const url = "data:text/plain;base64," + btoa("hello croc");
    expect(decodeDataUrlText(url)).toBe("hello croc");
  });

  it("decodes multibyte UTF-8 correctly", () => {
    const bytes = new TextEncoder().encode("hello 🐊 ünïcodé");
    const b64 = btoa(String.fromCharCode(...bytes));
    expect(decodeDataUrlText(`data:text/plain;charset=utf-8;base64,${b64}`)).toBe(
      "hello 🐊 ünïcodé"
    );
  });

  it("returns empty string for malformed input", () => {
    expect(decodeDataUrlText("not-a-data-url")).toBe("");
  });
});

describe("previewFor", () => {
  it("keeps the text limit at a quarter megabyte", () => {
    expect(previewLimits.text).toBe(256 * 1024);
  });

  it("allows files up to their kind's limit", () => {
    expect(previewFor("a.txt", previewLimits.text)).toBe("text");
    expect(previewFor("a.png", 1024)).toBe("image");
    expect(previewFor("a.mp4", previewLimits.video)).toBe("video");
  });

  it("refuses files over the limit, of unknown size, or without a preview", () => {
    expect(previewFor("a.txt", previewLimits.text + 1)).toBeNull();
    expect(previewFor("a.png", previewLimits.image + 1)).toBeNull();
    expect(previewFor("a.mp3", previewLimits.audio + 1)).toBeNull();
    expect(previewFor("a.png", undefined)).toBeNull();
    expect(previewFor("a.exe", 10)).toBeNull();
  });
});
