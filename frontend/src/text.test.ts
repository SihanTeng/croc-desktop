import { describe, expect, it } from "vitest";
import { displayName } from "./text";

// Build test strings from code points so the source itself stays free of
// invisible characters (and formatters cannot unescape them).
const c = (...points: number[]) => String.fromCodePoint(...points);
const shown = (point: number) => `⟨U+${point.toString(16).toUpperCase().padStart(4, "0")}⟩`;

describe("displayName", () => {
  it("leaves ordinary names alone", () => {
    expect(displayName("report.pdf")).toBe("report.pdf");
    expect(displayName("日本語 ファイル.txt")).toBe("日本語 ファイル.txt");
    // emoji ZWJ sequences keep their joiners
    const family = `família ${c(0x1f468, 0x200d, 0x1f469, 0x200d, 0x1f467)}.png`;
    expect(displayName(family)).toBe(family);
  });

  it("handles empty input", () => {
    expect(displayName("")).toBe("");
    expect(displayName(undefined)).toBe("");
    expect(displayName(null)).toBe("");
  });

  it("makes bidi overrides visible", () => {
    expect(displayName(`invoice${c(0x202e)}fdp.exe`)).toBe(`invoice${shown(0x202e)}fdp.exe`);
    for (const p of [0x202a, 0x202b, 0x202c, 0x202d]) {
      expect(displayName(`a${c(p)}b`)).toBe(`a${shown(p)}b`);
    }
  });

  it("makes isolates, marks and the Arabic letter mark visible", () => {
    for (const p of [0x2066, 0x2067, 0x2068, 0x2069, 0x200e, 0x200f, 0x061c]) {
      expect(displayName(`x${c(p)}y`)).toBe(`x${shown(p)}y`);
    }
  });

  it("makes C0/C1 controls, DEL, zero-width space and BOM visible", () => {
    for (const p of [0x00, 0x09, 0x0a, 0x1f, 0x7f, 0x85, 0x9f, 0x200b, 0x2028, 0xfeff]) {
      expect(displayName(`x${c(p)}y`)).toBe(`x${shown(p)}y`);
    }
  });

  it("keeps ordinary characters next to the controls", () => {
    expect(displayName(`${c(0xfeff)}name${c(0x200b)}.txt`)).toBe(
      `${shown(0xfeff)}name${shown(0x200b)}.txt`
    );
  });
});
