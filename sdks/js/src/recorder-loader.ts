import type { record } from "rrweb";

export type Recorder = typeof record;

/**
 * Loads the session recorder the first time a recording starts, so a page that
 * does not record never downloads it. A bundler splits the import into its own
 * chunk. The script-tag build swaps this module for recorder-loader.iife.ts.
 */
export function loadRecorder(_endpoint: string): Promise<Recorder> {
  return import("rrweb").then((m) => m.record);
}
