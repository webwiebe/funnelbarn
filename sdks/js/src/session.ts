import { SESSION_EXPIRY_KEY, SESSION_KEY, SESSION_STARTED_KEY } from "./types.js";
import { generateSessionID } from "./helpers.js";

/**
 * Returns the current session ID, starting a new one when the idle window has
 * passed or the session is older than maxAge. Empty without the storage it
 * keeps the session in.
 *
 * By default the session lives in localStorage and is shared by every tab. With
 * useSessionStorage it lives in sessionStorage, so it ends with the tab, and
 * nothing about it is written to localStorage; a session an earlier version
 * left there is removed.
 */
export function getOrCreateSessionID(
  timeout: number,
  maxAge: number,
  useSessionStorage = false,
): string {
  if (useSessionStorage) {
    return tabSessionID(timeout, maxAge);
  }
  if (typeof localStorage === "undefined") {
    return "";
  }
  return sessionIDIn(localStorage, timeout, maxAge);
}

function tabSessionID(timeout: number, maxAge: number): string {
  // Reading the storage objects throws when the browser blocks storage.
  try {
    dropSharedSession();
    if (typeof sessionStorage === "undefined") return "";
    return sessionIDIn(sessionStorage, timeout, maxAge);
  } catch {
    return "";
  }
}

// dropSharedSession removes the session an earlier version, or the default
// mode, kept in localStorage, so tab mode leaves nothing there.
function dropSharedSession(): void {
  if (typeof localStorage === "undefined" || localStorage.getItem(SESSION_KEY) === null) return;
  localStorage.removeItem(SESSION_KEY);
  localStorage.removeItem(SESSION_EXPIRY_KEY);
  localStorage.removeItem(SESSION_STARTED_KEY);
}

function sessionIDIn(store: Storage, timeout: number, maxAge: number): string {
  const now = Date.now();
  const expiry = parseInt(store.getItem(SESSION_EXPIRY_KEY) ?? "0", 10);
  const startedAt = parseInt(store.getItem(SESSION_STARTED_KEY) ?? "0", 10);

  // The idle window slides on every event, so on its own it never expires a
  // session that keeps seeing activity. Age it out as well.
  const idle = now >= expiry;
  const tooOld = startedAt > 0 && now - startedAt >= maxAge;
  const existing = store.getItem(SESSION_KEY);

  if (!idle && !tooOld && existing) {
    // Extend session expiry on activity.
    store.setItem(SESSION_EXPIRY_KEY, String(now + timeout));
    return existing;
  }

  // New session.
  const id = generateSessionID();
  store.setItem(SESSION_KEY, id);
  store.setItem(SESSION_EXPIRY_KEY, String(now + timeout));
  store.setItem(SESSION_STARTED_KEY, String(now));
  return id;
}
