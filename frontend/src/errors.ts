// errMsg turns anything a rejected promise can carry into a display string.
// Wails rejects bound calls with Error subclasses whose message is the Go
// error text; anything else is stringified.
export function errMsg(e: unknown): string {
  if (e instanceof Error) return e.message;
  if (typeof e === "string") return e;
  if (e && typeof e === "object" && "message" in e && typeof e.message === "string") {
    return e.message;
  }
  return String(e);
}

/** log a failure nobody needs to see in the UI */
export function warn(context: string) {
  return (e: unknown) => console.warn(`${context}:`, errMsg(e));
}
