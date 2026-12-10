import { describe, expect, it } from "vitest";
import { Settings } from "../bindings/croc-desktop/models";
import { changedFields, rebaseDraft } from "./settingsStore";

const base = Settings.createFrom({
  relayAddress: "relay.example:9009",
  downloadDir: "/home/me/Downloads",
  theme: "system",
  overwrite: false,
  savedCodes: [{ name: "a", code: "aaaaaa" }],
});

describe("settings form rebase", () => {
  it("replaces an untouched form with the incoming settings", () => {
    const incoming = Settings.createFrom({ ...base, downloadDir: "/data", savedCodes: [] });
    const next = rebaseDraft({ ...base }, base, incoming);
    expect(next).toBe(incoming);
  });

  it("keeps the user's edits and takes untouched fields from the incoming settings", () => {
    const draft = { ...base, relayAddress: "mine:9009", overwrite: true };
    const incoming = Settings.createFrom({
      ...base,
      downloadDir: "/data",
      theme: "dark",
      savedCodes: [{ name: "b", code: "bbbbbb" }],
    });
    const next = rebaseDraft(draft, base, incoming);
    expect(next.relayAddress).toBe("mine:9009");
    expect(next.overwrite).toBe(true);
    expect(next.downloadDir).toBe("/data");
    expect(next.theme).toBe("dark");
    expect(next.savedCodes).toEqual([{ name: "b", code: "bbbbbb" }]);
  });

  it("saved codes never make the form dirty", () => {
    const draft = { ...base, savedCodes: [] };
    expect(changedFields(draft, base)).toEqual([]);
  });

  it("lists edited fields", () => {
    expect(changedFields({ ...base, theme: "dark" }, base)).toEqual(["theme"]);
  });
});
