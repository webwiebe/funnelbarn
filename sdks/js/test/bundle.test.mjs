// The script-tag build (#679): sdk.js stays small and adds sdk-recorder.js to
// the page only when a recording starts.
import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { gzipSync } from 'node:zlib';
import vm from 'node:vm';

const read = (file) => readFileSync(new URL(`../dist/iife/${file}`, import.meta.url), 'utf8');
const sdk = read('funnelbarn.js');
const recorder = read('funnelbarn-recorder.js');

const SDK_GZIP_LIMIT = 15 * 1024;
const settle = async () => {
  for (let i = 0; i < 5; i++) await new Promise((resolve) => setImmediate(resolve));
};

// Runs sdk.js as a page would, with the script tag's attributes, and records
// the script tags it adds and the requests it makes.
function load({ attributes = {}, serverRecording = false, src = 'https://fb.example/sdk.js' } = {}) {
  const added = [];
  const requests = [];
  const storage = () => {
    const values = new Map();
    return {
      getItem: (k) => values.get(k) ?? null,
      setItem: (k, v) => values.set(k, String(v)),
      removeItem: (k) => values.delete(k),
    };
  };
  const currentScript = {
    src,
    nonce: 'n0nce',
    getAttribute: (name) => attributes[name] ?? null,
    hasAttribute: (name) => name in attributes,
  };
  const context = {
    URL, URLSearchParams, crypto: globalThis.crypto, console,
    navigator: { userAgent: 'Mozilla/5.0', webdriver: false, language: 'en' },
    location: new URL('https://shop.example/cart'),
    sessionStorage: storage(),
    localStorage: storage(),
    screen: { width: 1280, height: 720 },
    setInterval: () => 1,
    clearInterval: () => {},
    setTimeout: () => 1,
    clearTimeout: () => {},
    addEventListener: () => {},
    removeEventListener: () => {},
    fetch: async (url) => {
      requests.push(String(url));
      return {
        ok: true,
        status: 200,
        json: async () => ({ enabled: serverRecording, sample_rate: 1, rules: [] }),
      };
    },
    document: {
      currentScript,
      referrer: '',
      title: 'cart',
      hidden: false,
      addEventListener: () => {},
      createElement: () => ({ remove() {} }),
      head: { appendChild: (tag) => added.push(tag) },
    },
  };
  context.window = context;
  vm.createContext(context);
  vm.runInContext(sdk, context);
  return { context, added, requests };
}

// Stands in for sdk-recorder.js having run.
function arrive(context, tag) {
  const calls = [];
  context.__funnelbarnRecord = (options) => {
    calls.push(options);
    return () => {};
  };
  tag.onload();
  return calls;
}

const tracked = { 'data-api-key': 'key' };
const recording = { ...tracked, 'data-recording': 'true' };

describe('script-tag bundle (#679)', () => {
  it('keeps the event-only script at most 15 KB gzip', () => {
    const size = gzipSync(sdk, { level: 6 }).length;
    assert.ok(size <= SDK_GZIP_LIMIT, `sdk.js is ${size} bytes gzip, limit ${SDK_GZIP_LIMIT}`);
  });

  it('has rrweb in the recorder file only', () => {
    assert.ok(!sdk.includes('rr-block'));
    assert.ok(recorder.includes('rr-block'));
    assert.ok(recorder.includes('__funnelbarnRecord'));
  });

  it('adds no recorder when recording is off', async () => {
    const { added, requests } = load({ attributes: tracked });
    await settle();
    assert.ok(requests.some((url) => url.endsWith('/api/v1/recording-config')));
    assert.equal(added.length, 0);
  });

  it('adds no recorder on a page that rules recording out', async () => {
    const { added, requests } = load({
      attributes: { ...recording, 'data-no-recording': '' },
      serverRecording: true,
    });
    await settle();
    assert.equal(added.length, 0);
    assert.ok(!requests.some((url) => url.endsWith('/api/v1/recording-config')));
  });

  it('adds the recorder next to sdk.js and masks from the first frame', async () => {
    const { context, added } = load({ attributes: recording });
    assert.equal(added.length, 1);
    assert.equal(added[0].src, 'https://fb.example/sdk-recorder.js');
    assert.equal(added[0].nonce, 'n0nce');
    const calls = arrive(context, added[0]);
    await settle();
    assert.equal(calls.length, 1);
    assert.equal(calls[0].maskAllInputs, true);
    assert.equal(calls[0].maskInputFn('secret', { getAttribute: () => 'email' }), '******');
    assert.ok(calls[0].maskTextSelector.includes('contenteditable'));
  });

  it('adds the recorder once when the project turns recording on', async () => {
    const { added } = load({ attributes: tracked, serverRecording: true });
    await settle();
    assert.equal(added.length, 1);
    assert.equal(added[0].src, 'https://fb.example/sdk-recorder.js');
  });

  it('does not record when the project says off while the recorder loads', async () => {
    const { context, added } = load({ attributes: recording, serverRecording: false });
    await settle(); // the config answer arrives first
    const calls = arrive(context, added[0]);
    await settle();
    assert.equal(calls.length, 0);
  });

  it('asks the endpoint when the file next to sdk.js is missing', async () => {
    const { added } = load({
      attributes: { ...recording, 'data-endpoint': 'https://fb.example' },
      serverRecording: true,
      src: 'https://shop.example/vendor/sdk.js',
    });
    assert.equal(added[0].src, 'https://shop.example/vendor/sdk-recorder.js');
    added[0].onerror();
    await settle();
    assert.equal(added[1].src, 'https://fb.example/sdk-recorder.js');
  });

  it('sends to the origin from the legacy script path', async () => {
    const { requests } = load({ attributes: tracked, src: 'https://fb.example/sdk/funnelbarn.js' });
    await settle();
    assert.ok(requests.includes('https://fb.example/api/v1/recording-config'), requests.join(' '));
  });
});
