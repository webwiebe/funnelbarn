import type { Recorder } from "./recorder-loader.js";

// The script-tag build's loadRecorder: the recorder is a second file,
// sdk-recorder.js, added to the page only when a recording starts.

declare global {
  interface Window {
    __funnelbarnRecord?: Recorder;
  }
}

const RECORDER_FILE = "sdk-recorder.js";

// document.currentScript is only set while this file is first running.
const ownTag = typeof document !== "undefined" ? (document.currentScript as HTMLScriptElement | null) : null;
const ownSrc = ownTag?.src;
const nonce = ownTag?.nonce;

let loading: Promise<Recorder> | undefined;

// Next to sdk.js first, then on the FunnelBarn endpoint, which covers a site
// that serves its own copy of sdk.js.
function recorderURLs(endpoint: string): string[] {
  const urls = ownSrc ? [new URL(RECORDER_FILE, ownSrc).href] : [];
  const onEndpoint = `${endpoint}/${RECORDER_FILE}`;
  return urls.includes(onEndpoint) ? urls : [...urls, onEndpoint];
}

function addScript(url: string): Promise<Recorder> {
  return new Promise((resolve, reject) => {
    const tag = document.createElement("script");
    tag.src = url;
    tag.async = true;
    // A page with a nonce-based script policy needs it on this tag too.
    if (nonce) tag.nonce = nonce;
    tag.onload = () => {
      if (window.__funnelbarnRecord) resolve(window.__funnelbarnRecord);
      else reject(new Error(`no recorder in ${url}`));
    };
    tag.onerror = () => {
      tag.remove();
      reject(new Error(`cannot load ${url}`));
    };
    (document.head ?? document.documentElement).appendChild(tag);
  });
}

function addFirst([url, ...rest]: string[]): Promise<Recorder> {
  return addScript(url).catch((err) => {
    if (!rest.length) throw err;
    return addFirst(rest);
  });
}

export function loadRecorder(endpoint: string): Promise<Recorder> {
  if (window.__funnelbarnRecord) return Promise.resolve(window.__funnelbarnRecord);
  loading ??= addFirst(recorderURLs(endpoint)).catch((err) => {
    loading = undefined; // a later start tries again
    throw err;
  });
  return loading;
}
