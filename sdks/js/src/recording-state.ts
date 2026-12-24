import { generateSessionID } from "./helpers.js";
import { RECORDING_STATE_KEY } from "./types.js";
import type { RecordingState } from "./types.js";

// Per-tab recording continuity. Persisted to sessionStorage on unload so a
// full-page navigation resumes the same recording instead of starting a new
// one: a visitor's whole journey becomes a single, continuous replay.

export function saveRecordingState(state: RecordingState): void {
  if (typeof sessionStorage === "undefined" || !state.id) return;
  try {
    sessionStorage.setItem(RECORDING_STATE_KEY, JSON.stringify(state));
  } catch {
    // sessionStorage may be full or unavailable; continuity is best-effort.
  }
}

export function resumeRecordingState(sessionTimeout: number): RecordingState | null {
  if (typeof sessionStorage === "undefined") return null;
  let raw: string | null;
  try {
    raw = sessionStorage.getItem(RECORDING_STATE_KEY);
  } catch {
    return null;
  }
  if (!raw) return null;
  try {
    const state = JSON.parse(raw) as RecordingState;
    // Discard stale state so a tab left idle past the session window starts a
    // new recording rather than stitching onto an abandoned one.
    if (!state.id || Date.now() - state.savedAt > sessionTimeout) {
      return null;
    }
    return state;
  } catch {
    return null;
  }
}

// The recording this page load writes to. A recent one saved on the previous
// page's unload is resumed (same recording_id, increasing chunk_index), so a
// visitor's journey is one replay; the new page's full snapshot becomes a later
// chunk that the player re-anchors on. Otherwise a new one starts at chunk 0.
export function openRecording(sessionTimeout: number) {
  const saved = resumeRecordingState(sessionTimeout);
  if (saved) {
    return { ...saved, startMs: Date.now() - saved.elapsedMs, resumed: true };
  }
  const startedAt = new Date().toISOString();
  return { id: generateSessionID(), chunkIndex: 0, startedAt, startMs: Date.now(), resumed: false };
}

export function clearRecordingState(): void {
  if (typeof sessionStorage === "undefined") return;
  try {
    sessionStorage.removeItem(RECORDING_STATE_KEY);
  } catch {
    // ignore
  }
}
