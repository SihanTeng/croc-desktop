// Peer-supplied names and paths are untrusted text. Invisible bidi controls
// can make "invoice<U+202E>fdp.exe" render as "invoiceexe.pdf", and other
// control characters can hide or reorder parts of a name. displayName makes
// every such character visible as ⟨U+XXXX⟩ so what the user reads is what is
// on disk. Joiners (U+200C/U+200D) are kept: emoji sequences and several
// scripts depend on them and they cannot reorder text.

// Cc (C0, DEL, C1), the Arabic letter mark, zero-width space, LRM/RLM,
// line/paragraph separators, the bidi embeddings/overrides, invisible
// operators, the bidi isolates, deprecated format characters and the BOM.
const suspicious = new RegExp(
  "[" +
    "\\u0000-\\u001F\\u007F-\\u009F" +
    "\\u061C" +
    "\\u200B\\u200E\\u200F" +
    "\\u2028-\\u202E" +
    "\\u2060-\\u2064" +
    "\\u2066-\\u206F" +
    "\\uFEFF" +
    "]",
  "g"
);

function codepoint(ch: string): string {
  const hex = ch.charCodeAt(0).toString(16).toUpperCase().padStart(4, "0");
  return `⟨U+${hex}⟩`;
}

/** render an untrusted file name or path with control characters made visible */
export function displayName(name: string | null | undefined): string {
  if (!name) return "";
  return name.replace(suspicious, codepoint);
}
