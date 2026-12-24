// What is sent about a page view when the visitor leaves it: its web vitals and
// what they did on it (see ./activity.ts).

import { PageActivity, type PageActivityHooks, type PageActivityOptions } from "./activity.js";
import { observePerformance } from "./browser.js";
import type { EventPayload } from "./types.js";

export class ViewReport {
  vitals: Record<string, number> = {};
  private pageViewId?: string;
  // Captured when the view starts: a report can be sent after an SPA navigation
  // (#296), and a tab left long enough must not start a new session by closing.
  private url?: string;
  private sessionID = "";
  private sent = false;
  private activity?: PageActivity;

  /** Start listening. Call once, in a browser. */
  watch(options: PageActivityOptions, hooks: PageActivityHooks): void {
    if (typeof document !== "undefined") this.activity = new PageActivity(options, hooks);
    observePerformance("largest-contentful-paint", (list) => {
      const entries = list.getEntries();
      if (entries.length) this.vitals.lcp = Math.round(entries[entries.length - 1].startTime);
    });
    observePerformance("paint", (list) => {
      const e = list.getEntriesByName("first-contentful-paint")[0];
      if (e) this.vitals.fcp = Math.round(e.startTime);
    });
  }

  start(pageViewId: string, url: string | undefined, sessionID: string): void {
    this.vitals = {};
    this.pageViewId = pageViewId;
    this.url = url;
    this.sessionID = sessionID;
    this.sent = false;
    this.activity?.reset();
  }

  /**
   * The report of the current view, if there is one to send: its web vitals the
   * first time, and its activity whenever enough was added since the last one.
   */
  take(): EventPayload | undefined {
    if (!this.pageViewId) return undefined;
    const activity = this.activity?.unreported();
    if (!activity && (this.sent || Object.keys(this.vitals).length === 0)) return undefined;
    this.sent = true;
    return {
      name: "web_vitals",
      url: this.url,
      page_view_id: this.pageViewId,
      session_id: this.sessionID,
      properties: { ...this.vitals, ...activity },
      timestamp: new Date().toISOString(),
    };
  }
}
