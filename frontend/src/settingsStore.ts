// One shared copy of the saved Settings for every view.
//
// The backend owns the settings and announces each saved state with a
// settings:changed event (after SaveSettings and SetSavedCodes). Views read
// the latest snapshot through useSettings() instead of keeping their own
// stale copies, so e.g. the Receive view follows a new download folder and
// saved codes added on Receive never get overwritten by the Settings form.

import { useSyncExternalStore } from "react";
import { App as Backend, SavedCode, Settings, onEvent } from "./api";
import { warn } from "./errors";

let current: Settings | null = null;
const listeners = new Set<() => void>();
let started = false;

function normalize(s: Settings): Settings {
  // Go marshals an empty slice as null
  return { ...s, savedCodes: s.savedCodes ?? [] };
}

function publish(s: Settings): Settings {
  current = normalize(s);
  for (const l of listeners) l();
  return current;
}

function start() {
  if (started) return;
  started = true;
  // subscribe before fetching so a change between the two is not lost
  onEvent<Settings>("settings:changed", (s) => s && publish(s));
  Backend.GetSettings()
    .then((s) => {
      // an event that arrived meanwhile is at least as new as this snapshot
      if (!current) publish(s);
    })
    .catch(warn("loading settings"));
}

function subscribe(cb: () => void) {
  start();
  listeners.add(cb);
  return () => {
    listeners.delete(cb);
  };
}

function snapshot() {
  return current;
}

/** the latest saved settings, or null until they have loaded */
export function useSettings(): Settings | null {
  return useSyncExternalStore(subscribe, snapshot);
}

/** validate and save the Settings form; rejects with the backend's message */
export async function saveSettings(s: Settings): Promise<Settings> {
  await Backend.SaveSettings(s);
  // the event carries the same state; fetch too so the caller gets the
  // backend-normalized values even if the event is delayed
  return publish(await Backend.GetSettings());
}

/** replace the remembered receive codes; rejects with the backend's message */
export async function setSavedCodes(codes: SavedCode[]): Promise<Settings> {
  return publish(await Backend.SetSavedCodes(codes));
}

// ---- form merging (pure, unit-tested) ----

type Key = keyof Settings;

function same(a: unknown, b: unknown): boolean {
  if (a === b) return true;
  if (typeof a !== "object" || typeof b !== "object" || a === null || b === null) return false;
  return JSON.stringify(a) === JSON.stringify(b);
}

/** fields the user changed in the form relative to the settings it started from */
export function changedFields(draft: Settings, base: Settings): Key[] {
  return (Object.keys({ ...base, ...draft }) as Key[]).filter(
    (k) => k !== "savedCodes" && !same(draft[k], base[k])
  );
}

/**
 * Rebase a form draft onto newly saved settings. Fields the user has not
 * touched (draft equals the base the form started from) take the incoming
 * value; fields being edited keep the user's value. Saved codes are not part
 * of the form and always follow the incoming settings.
 */
export function rebaseDraft(draft: Settings, base: Settings, incoming: Settings): Settings {
  const edited = new Set(changedFields(draft, base));
  if (edited.size === 0) return incoming;
  const next = { ...incoming } as Record<Key, unknown>;
  for (const k of edited) next[k] = draft[k];
  next.savedCodes = incoming.savedCodes;
  return next as unknown as Settings;
}
