// Pure helpers for file previews, extracted for unit testing.

export type PreviewKind = "image" | "video" | "audio" | "text";

const previewExts: Record<string, PreviewKind> = {
  png: "image",
  jpg: "image",
  jpeg: "image",
  gif: "image",
  webp: "image",
  svg: "image",
  bmp: "image",
  avif: "image",
  ico: "image",
  mp4: "video",
  webm: "video",
  mkv: "video",
  mov: "video",
  m4v: "video",
  avi: "video",
  mp3: "audio",
  wav: "audio",
  ogg: "audio",
  flac: "audio",
  m4a: "audio",
  opus: "audio",
  txt: "text",
  md: "text",
  json: "text",
  log: "text",
  csv: "text",
};

// Previews travel from the backend as base64 data: URLs (≈4/3 of the file
// size, held in memory while the row is open). Larger files are listed but
// not previewed.
export const previewLimits: Record<PreviewKind, number> = {
  text: 256 * 1024,
  image: 20 * 1024 * 1024,
  audio: 64 * 1024 * 1024,
  video: 64 * 1024 * 1024,
};

export function previewKind(name: string): PreviewKind | null {
  const ext = name.split(".").pop()?.toLowerCase() ?? "";
  return previewExts[ext] ?? null;
}

/**
 * The preview kind for a file of this name and size, or null when it has no
 * preview: unknown type, unknown size, or over the kind's limit.
 */
export function previewFor(name: string, size: number | null | undefined): PreviewKind | null {
  const kind = previewKind(name);
  if (!kind || size == null || size < 0) return null;
  return size <= previewLimits[kind] ? kind : null;
}

export function decodeDataUrlText(dataUrl: string): string {
  const i = dataUrl.indexOf(",");
  if (i < 0) return "";
  const bytes = Uint8Array.from(atob(dataUrl.slice(i + 1)), (c) => c.charCodeAt(0));
  return new TextDecoder().decode(bytes);
}
