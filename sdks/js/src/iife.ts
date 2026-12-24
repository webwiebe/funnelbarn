/**
 * IIFE entry point for script-tag usage.
 *
 * Exposes a `window.funnelbarn` global with `init`, `track`, `page`, and
 * `identify` convenience functions that delegate to a shared FunnelBarnClient
 * instance. Auto-initialises when loaded with a data-api-key attribute:
 *
 *   <script src="/sdk.js" data-api-key="your-key" defer></script>
 */

import { FunnelBarnClient, FunnelBarnOptions } from "./index.js";

let _client: FunnelBarnClient | null = null;

function init(options: FunnelBarnOptions): void {
  _client = new FunnelBarnClient(options);
}

function track(name: string, properties?: Record<string, unknown>): void {
  _client?.track(name, properties);
}

function page(properties?: Record<string, unknown>): void {
  _client?.page(properties);
}

function identify(userId: string): void {
  _client?.identify(userId);
}

export { init, track, page, identify };

// Auto-init from script tag data attributes:
//   <script src="/sdk.js" data-api-key="fb_xxx" data-environment="staging"></script>
if (typeof document !== "undefined") {
  const script = document.currentScript as HTMLScriptElement | null;
  if (script) {
    const apiKey = script.getAttribute("data-api-key");
    if (apiKey) {
      const endpoint = script.getAttribute("data-endpoint") || script.src.replace(/\/(sdk\/funnelbarn|sdk)\.js.*$/, "");
      const projectName = script.getAttribute("data-project-name") ?? undefined;
      const environment = script.getAttribute("data-environment") ?? undefined;
      const recording = script.getAttribute("data-recording") === "true";
      // A bare attribute or any value but "false" switches a flag on.
      const flag = (name: string) => script.hasAttribute(name) && script.getAttribute(name) !== "false";
      init({
        apiKey, endpoint, projectName, environment, recording,
        disableRecording: flag("data-no-recording"),
        stripQuery: flag("data-strip-query"),
        disableSessionSignals: flag("data-no-session-signals"),
        disableActivity: flag("data-no-activity"),
        disableClickOuts: flag("data-no-click-outs"),
        disableFormTracking: flag("data-no-form-tracking"),
      });
      page();
    }
  }
}
