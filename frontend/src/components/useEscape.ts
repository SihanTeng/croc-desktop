import { useEffect, useRef } from "react";

// Overlays (modals, the camera scanner) own the Escape key while open. A
// single capture-phase listener hands it to the most recently opened overlay
// and stops it there, so app-wide shortcuts (Esc cancels a transfer) never
// fire behind an overlay.

type Entry = { current: (() => void) | null };
const stack: Entry[] = [];

function onKeyDown(e: KeyboardEvent) {
  if (e.key !== "Escape" || e.isComposing || stack.length === 0) return;
  e.preventDefault();
  e.stopPropagation();
  stack[stack.length - 1].current?.();
}

/**
 * Claim Escape while the calling component is mounted. handler null means
 * "swallow Escape but do nothing" (a prompt that must be answered).
 */
export function useEscape(handler: (() => void) | null) {
  const ref = useRef<(() => void) | null>(handler);
  useEffect(() => {
    ref.current = handler;
  }, [handler]);

  useEffect(() => {
    const entry: Entry = ref;
    if (stack.length === 0) window.addEventListener("keydown", onKeyDown, true);
    stack.push(entry);
    return () => {
      const i = stack.lastIndexOf(entry);
      if (i >= 0) stack.splice(i, 1);
      if (stack.length === 0) window.removeEventListener("keydown", onKeyDown, true);
    };
  }, []);
}
