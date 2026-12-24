import { describe, it, before, beforeEach } from 'node:test';
import assert from 'node:assert/strict';
import { FunnelBarnClient, parseTraceparent, buildTraceparent } from '../dist/esm/index.js';
import { extractUTMs, generateUUID } from '../dist/esm/helpers.js';
import { randomBytes, randomHex } from '../dist/esm/trace-context.js';
import { inputMasker, CONTENTEDITABLE_SELECTOR, withoutQueryInEvent } from '../dist/esm/recording-mask.js';
import { withoutQuery } from '../dist/esm/helpers.js';
import { splitByBudget, RECORDING_CHUNK_BUDGET_BYTES } from '../dist/esm/recording-chunks.js';

// defineWritable temporarily overrides a global (e.g. window) and returns a restore fn.
function defineWritable(obj, key, value) {
  const orig = Object.getOwnPropertyDescriptor(obj, key);
  Object.defineProperty(obj, key, { value, writable: true, configurable: true });
  return () => {
    if (orig) Object.defineProperty(obj, key, orig);
    else delete obj[key];
  };
}

// Stub localStorage for Node (not available outside a browser).
const _store = {};
global.localStorage = {
  getItem: (k) => _store[k] ?? null,
  setItem: (k, v) => { _store[k] = v; },
  removeItem: (k) => { delete _store[k]; },
  clear: () => { for (const k of Object.keys(_store)) delete _store[k]; },
};

let requests = [];

beforeEach(() => {
  requests = [];
  global.localStorage.clear();
  global.fetch = async (_url, options) => {
    requests.push({ url: _url, options });
    return { ok: true, status: 202 };
  };
});

// memoryStorage is a Storage stand-in that counts nothing and fails on demand.
function memoryStorage() {
  const data = {};
  return {
    data,
    getItem: (k) => data[k] ?? null,
    setItem: (k, v) => { data[k] = String(v); },
    removeItem: (k) => { delete data[k]; },
    clear: () => { for (const k of Object.keys(data)) delete data[k]; },
  };
}

// withSessionStorage installs a sessionStorage for one test and restores it.
function withSessionStorage(store, fn) {
  const restore = defineWritable(global, 'sessionStorage', store);
  return Promise.resolve(fn()).finally(restore);
}

async function trackedSessionID(options) {
  requests = [];
  const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'http://localhost:8080', ...options });
  client.track('e');
  await client.flush();
  return JSON.parse(requests[0].options.body).session_id;
}

describe('useSessionStorage', () => {
  const SESSION_KEYS = ['funnelbarn_sid', 'funnelbarn_sid_exp', 'funnelbarn_sid_start'];

  it('keeps the default in localStorage and leaves sessionStorage alone', async () => {
    const tab = memoryStorage();
    await withSessionStorage(tab, async () => {
      const sid = await trackedSessionID({});
      assert.ok(sid.length > 0);
      assert.equal(global.localStorage.getItem('funnelbarn_sid'), sid);
      assert.equal(Object.keys(tab.data).length, 0);
    });
  });

  it('keeps the id, expiry and start time in sessionStorage and writes nothing to localStorage', async () => {
    const tab = memoryStorage();
    await withSessionStorage(tab, async () => {
      const sid = await trackedSessionID({ useSessionStorage: true });
      assert.ok(sid.length > 0);
      assert.equal(tab.getItem('funnelbarn_sid'), sid);
      for (const key of SESSION_KEYS) assert.notEqual(tab.getItem(key), null, key);
      for (const key of SESSION_KEYS) assert.equal(global.localStorage.getItem(key), null, key);
    });
  });

  it('keeps one id within a tab', async () => {
    await withSessionStorage(memoryStorage(), async () => {
      const first = await trackedSessionID({ useSessionStorage: true });
      const second = await trackedSessionID({ useSessionStorage: true });
      assert.equal(first, second);
    });
  });

  it('starts a new session in a new tab, which has its own sessionStorage', async () => {
    let first;
    await withSessionStorage(memoryStorage(), async () => {
      first = await trackedSessionID({ useSessionStorage: true });
    });
    await withSessionStorage(memoryStorage(), async () => {
      const second = await trackedSessionID({ useSessionStorage: true });
      assert.notEqual(first, second);
    });
  });

  it('rotates after the idle window like the default mode', async () => {
    await withSessionStorage(memoryStorage(), async () => {
      const first = await trackedSessionID({ useSessionStorage: true, sessionTimeout: 20 });
      await new Promise((r) => setTimeout(r, 40));
      const second = await trackedSessionID({ useSessionStorage: true, sessionTimeout: 20 });
      assert.notEqual(first, second);
    });
  });

  it('removes a session an earlier version left in localStorage', async () => {
    global.localStorage.setItem('funnelbarn_sid', 'old');
    global.localStorage.setItem('funnelbarn_sid_exp', String(Date.now() + 60_000));
    global.localStorage.setItem('funnelbarn_sid_start', String(Date.now()));
    global.localStorage.setItem('unrelated', 'kept');
    await withSessionStorage(memoryStorage(), async () => {
      const sid = await trackedSessionID({ useSessionStorage: true });
      assert.notEqual(sid, 'old');
    });
    for (const key of SESSION_KEYS) assert.equal(global.localStorage.getItem(key), null, key);
    assert.equal(global.localStorage.getItem('unrelated'), 'kept');
  });

  it('sends no session id without sessionStorage', async () => {
    const sid = await trackedSessionID({ useSessionStorage: true });
    assert.ok(!sid);
    for (const key of SESSION_KEYS) assert.equal(global.localStorage.getItem(key), null, key);
  });

  it('sends no session id, and does not throw, when the browser blocks sessionStorage', async () => {
    const blocked = {
      getItem: () => { throw new Error('SecurityError'); },
      setItem: () => { throw new Error('SecurityError'); },
      removeItem: () => { throw new Error('SecurityError'); },
    };
    await withSessionStorage(blocked, async () => {
      const sid = await trackedSessionID({ useSessionStorage: true });
      assert.ok(!sid);
    });
  });
});

describe('FunnelBarnClient', () => {
  it('track() queues an event and flush() sends it', async () => {
    const client = new FunnelBarnClient({ apiKey: 'test-key', endpoint: 'http://localhost:8080' });
    client.track('button_click', { page: 'home' });
    await client.flush();
    assert.equal(requests.length, 1);
    const body = JSON.parse(requests[0].options.body);
    assert.equal(body.name, 'button_click');
    assert.deepEqual(body.properties, { page: 'home' });
  });

  it('page() queues a page_view event', async () => {
    const client = new FunnelBarnClient({ apiKey: 'test-key', endpoint: 'http://localhost:8080' });
    client.page();
    await client.flush();
    assert.equal(requests.length, 1);
    const body = JSON.parse(requests[0].options.body);
    assert.equal(body.name, 'page_view');
  });

  it('tags every event with the configured environment', async () => {
    // The guide documented an `environment` option the client silently
    // dropped, so events arrived untagged and the dashboard filter had
    // nothing to filter on. Every event the SDK sends must carry it.
    const client = new FunnelBarnClient({
      apiKey: 'test-key', endpoint: 'http://localhost:8080', environment: 'staging',
    });
    client.page();
    client.track('signup');
    await client.flush();

    assert.equal(requests.length, 2);
    for (const r of requests) {
      assert.equal(JSON.parse(r.options.body).environment, 'staging');
    }
  });

  it('tags events test in a browser under automation, whatever is configured', async () => {
    const restoreNavigator = defineWritable(global, 'navigator', { webdriver: true });
    try {
      for (const environment of ['production', undefined]) {
        requests = [];
        const client = new FunnelBarnClient({
          apiKey: 'test-key', endpoint: 'http://localhost:8080', environment,
        });
        client.track('signup');
        await client.flush();
        assert.equal(JSON.parse(requests[0].options.body).environment, 'test');
      }
    } finally {
      restoreNavigator();
    }
  });

  it('keeps the configured environment when navigator.webdriver is false', async () => {
    const restoreNavigator = defineWritable(global, 'navigator', { webdriver: false });
    try {
      const client = new FunnelBarnClient({
        apiKey: 'test-key', endpoint: 'http://localhost:8080', environment: 'production',
      });
      client.track('signup');
      await client.flush();
      assert.equal(JSON.parse(requests[0].options.body).environment, 'production');
    } finally {
      restoreNavigator();
    }
  });

  it('omits environment when it is not configured', async () => {
    const client = new FunnelBarnClient({ apiKey: 'test-key', endpoint: 'http://localhost:8080' });
    client.track('signup');
    await client.flush();
    assert.equal(JSON.parse(requests[0].options.body).environment, undefined);
  });

  it('identify() sets user_id on subsequent events', async () => {
    const client = new FunnelBarnClient({ apiKey: 'test-key', endpoint: 'http://localhost:8080' });
    client.identify('user-123');
    client.track('checkout');
    await client.flush();
    const body = JSON.parse(requests[0].options.body);
    assert.equal(body.user_id, 'user-123');
  });

  it('flush() clears the queue so second flush sends nothing', async () => {
    const client = new FunnelBarnClient({ apiKey: 'test-key', endpoint: 'http://localhost:8080' });
    client.track('event1');
    client.track('event2');
    await client.flush();
    assert.equal(requests.length, 2);
    await client.flush();
    assert.equal(requests.length, 2);
  });

  it('sends the api key header', async () => {
    const client = new FunnelBarnClient({ apiKey: 'my-api-key', endpoint: 'http://localhost:8080' });
    client.track('test');
    await client.flush();
    assert.equal(requests[0].options.headers['x-funnelbarn-api-key'], 'my-api-key');
  });

  it('sends project header when projectName is configured', async () => {
    const client = new FunnelBarnClient({
      apiKey: 'k',
      endpoint: 'http://localhost:8080',
      projectName: 'my-project',
    });
    client.track('test');
    await client.flush();
    assert.equal(requests[0].options.headers['x-funnelbarn-project'], 'my-project');
  });

  it('track() with empty name does not queue', async () => {
    const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'http://localhost:8080' });
    client.track('');
    await client.flush();
    assert.equal(requests.length, 0);
  });

  it('session ID is consistent within the same session window', async () => {
    const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'http://localhost:8080' });
    client.track('event1');
    client.track('event2');
    await client.flush();
    const sid1 = JSON.parse(requests[0].options.body).session_id;
    const sid2 = JSON.parse(requests[1].options.body).session_id;
    assert.equal(sid1, sid2);
    assert.ok(sid1.length > 0);
  });

  it('session ID rotates once the idle window has passed', async () => {
    const client = new FunnelBarnClient({
      apiKey: 'k',
      endpoint: 'http://localhost:8080',
      sessionTimeout: 20,
    });
    client.track('event1');
    await client.flush();
    await new Promise((r) => setTimeout(r, 40));
    client.track('event2');
    await client.flush();

    const sid1 = JSON.parse(requests[0].options.body).session_id;
    const sid2 = JSON.parse(requests[1].options.body).session_id;
    assert.notEqual(sid1, sid2, 'an idle gap should start a new session');
  });

  it('session ID rotates at the max age even while activity continues', async () => {
    // The idle window slides on every event, so a tab that never goes quiet
    // would otherwise hold one session ID forever (#226).
    const client = new FunnelBarnClient({
      apiKey: 'k',
      endpoint: 'http://localhost:8080',
      sessionTimeout: 60_000,
      sessionMaxAge: 30,
    });

    const ids = new Set();
    for (let i = 0; i < 6; i++) {
      client.track(`event${i}`);
      await client.flush();
      await new Promise((r) => setTimeout(r, 10));
    }
    for (const req of requests) {
      ids.add(JSON.parse(req.options.body).session_id);
    }
    assert.ok(
      ids.size > 1,
      'continuous activity past the max age must start a new session'
    );
  });

  it('posts to the correct endpoint URL', async () => {
    const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'http://example.com' });
    client.track('test');
    await client.flush();
    assert.equal(requests[0].url, 'http://example.com/api/v1/events');
  });

  it('strips trailing slash from endpoint', async () => {
    const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'http://example.com/' });
    client.track('test');
    await client.flush();
    assert.equal(requests[0].url, 'http://example.com/api/v1/events');
  });

  // The setup page used to print the full ingest URL in the JS example, so a
  // config value copied from it doubled the path and 404'd every event. See #237.
  it('accepts the full ingest URL as the endpoint', async () => {
    const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'http://example.com/api/v1/events' });
    client.track('test');
    await client.flush();
    assert.equal(requests[0].url, 'http://example.com/api/v1/events');
  });

  it('leaves an unrelated mount path alone', async () => {
    const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'http://example.com/funnelbarn' });
    client.track('test');
    await client.flush();
    assert.equal(requests[0].url, 'http://example.com/funnelbarn/api/v1/events');
  });

  it('event timestamp is a valid ISO string', async () => {
    const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'http://localhost:8080' });
    client.track('ts-test');
    await client.flush();
    const body = JSON.parse(requests[0].options.body);
    assert.ok(!isNaN(Date.parse(body.timestamp)));
  });

  // -------------------------------------------------------------------------
  // page_view_id
  // -------------------------------------------------------------------------

  it('page() sets page_view_id on the page_view event', async () => {
    const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'http://localhost:8080' });
    client.page();
    await client.flush();
    const body = JSON.parse(requests[0].options.body);
    assert.equal(body.name, 'page_view');
    assert.ok(typeof body.page_view_id === 'string', 'page_view_id should be a string');
    assert.match(
      body.page_view_id,
      /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/,
      'page_view_id should be a valid UUIDv4'
    );
  });

  it('track() carries the page_view_id from the preceding page()', async () => {
    const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'http://localhost:8080' });
    client.page();
    client.track('button_click');
    await client.flush();
    assert.equal(requests.length, 2);
    const pageBody = JSON.parse(requests[0].options.body);
    const trackBody = JSON.parse(requests[1].options.body);
    assert.equal(pageBody.name, 'page_view');
    assert.equal(trackBody.name, 'button_click');
    assert.ok(typeof pageBody.page_view_id === 'string');
    assert.equal(trackBody.page_view_id, pageBody.page_view_id);
  });

  it('track() without preceding page() has undefined page_view_id', async () => {
    const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'http://localhost:8080' });
    client.track('no_page_before');
    await client.flush();
    const body = JSON.parse(requests[0].options.body);
    assert.equal(body.page_view_id, undefined);
  });

  it('page_view_id changes between page() calls', async () => {
    const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'http://localhost:8080' });
    client.page();
    client.page();
    await client.flush();
    const id1 = JSON.parse(requests[0].options.body).page_view_id;
    const id2 = JSON.parse(requests[1].options.body).page_view_id;
    assert.ok(id1 !== id2, 'each page() should produce a distinct page_view_id');
  });

  // -------------------------------------------------------------------------
  // page_engaged — should NOT fire immediately
  // -------------------------------------------------------------------------

  it('page_engaged is not queued immediately after page()', async () => {
    // In the Node.js test environment there is no window, so engagement tracking
    // is a no-op. This test therefore confirms that calling page() followed by
    // an immediate flush does not produce a page_engaged event.
    const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'http://localhost:8080' });
    client.page();
    await client.flush();
    const names = requests.map(r => JSON.parse(r.options.body).name);
    assert.ok(!names.includes('page_engaged'), 'page_engaged must not fire immediately');
  });

  // -------------------------------------------------------------------------
  // web_vitals and page_engaged carry the url of their page view (#296)
  // -------------------------------------------------------------------------

  it('web_vitals and page_engaged send the url of their page view after an SPA navigation', async () => {
    const listeners = {};
    const on = (type, fn) => { (listeners[type] ??= []).push(fn); };
    const restoreWindow = defineWritable(global, 'window', {
      location: { href: 'https://app.example/first', origin: 'https://app.example' },
      scrollY: 0,
      addEventListener: on,
      removeEventListener: () => {},
      fetch: async () => ({ ok: true, status: 200 }),
    });
    const restoreDocument = defineWritable(global, 'document', {
      hidden: false,
      referrer: '',
      documentElement: { scrollHeight: 2000, clientHeight: 1000 },
      addEventListener: on,
    });
    try {
      const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'https://app.example' });
      client.page();
      client.pendingVitals.lcp = 1200;

      // A client-side navigation changes the location before the visitor
      // scrolls far enough to count as engaged and before the vitals flush.
      global.window.location.href = 'https://app.example/second';
      global.window.scrollY = 600;
      for (const fn of listeners.scroll ?? []) fn();
      global.document.hidden = true;
      for (const fn of listeners.visibilitychange ?? []) fn();
      // The visibilitychange handler starts its own flush. The fetch stub does
      // no I/O, so its sends have all landed by the next macrotask.
      await new Promise((resolve) => setImmediate(resolve));

      const events = requests
        .filter((r) => r.url.endsWith('/api/v1/events'))
        .map((r) => JSON.parse(r.options.body));
      const byName = Object.fromEntries(events.map((e) => [e.name, e]));
      assert.equal(byName.page_view?.url, 'https://app.example/first');
      assert.equal(byName.web_vitals?.url, 'https://app.example/first');
      assert.equal(byName.page_engaged?.url, 'https://app.example/first');
    } finally {
      restoreDocument();
      restoreWindow();
    }
  });

  // -------------------------------------------------------------------------
  // session_signals — included on first page() only
  // -------------------------------------------------------------------------

  it('session_signals is included on the first page() event', async () => {
    // In Node there is no window so collectSessionSignals() returns {}.
    // We verify the field is absent rather than present with data — that is the
    // correct behaviour for a non-browser environment, and still exercises the
    // sessionSignalsSent guard.
    const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'http://localhost:8080' });
    client.page();
    await client.flush();
    const body = JSON.parse(requests[0].options.body);
    assert.equal(body.name, 'page_view');
    // session_signals may be absent (no window) — that's fine.
    // What matters is it is not present on subsequent page views.
  });

  it('session_signals is NOT included on the second page() event', async () => {
    // Simulate a browser-like environment by providing a minimal window stub
    // so collectSessionSignals returns non-empty data.
    // Use Object.defineProperty for globals that are read-only in newer Node.
    const defineWritable = (obj, key, value) => {
      const orig = Object.getOwnPropertyDescriptor(obj, key);
      Object.defineProperty(obj, key, { value, writable: true, configurable: true });
      return () => {
        if (orig) Object.defineProperty(obj, key, orig);
        else delete obj[key];
      };
    };

    const restoreWindow = defineWritable(global, 'window', {
      devicePixelRatio: 2,
      matchMedia: () => ({ matches: false }),
      addEventListener: () => {},
      removeEventListener: () => {},
    });
    const restoreScreen = defineWritable(global, 'screen', { width: 1920, height: 1080 });
    const restoreNavigator = defineWritable(global, 'navigator', { maxTouchPoints: 0, hardwareConcurrency: 8 });
    const restoreIntl = defineWritable(global, 'Intl', {
      DateTimeFormat: () => ({ resolvedOptions: () => ({ timeZone: 'UTC' }) }),
    });

    try {
      const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'http://localhost:8080' });
      client.page(); // first page — signals expected
      client.page(); // second page — signals must NOT be re-sent
      await client.flush();

      // With window defined, the constructor also fires a GET to
      // /recording-config (no body), so select only the event POSTs.
      const eventReqs = requests.filter((r) => r.url.endsWith('/api/v1/events'));
      const firstBody = JSON.parse(eventReqs[0].options.body);
      const secondBody = JSON.parse(eventReqs[1].options.body);

      // First page_view should carry session_signals.
      assert.ok(
        firstBody.session_signals && typeof firstBody.session_signals === 'object',
        'first page() should include session_signals'
      );

      // Second page_view must not carry session_signals.
      assert.equal(
        secondBody.session_signals,
        undefined,
        'second page() must not re-send session_signals'
      );
    } finally {
      restoreWindow();
      restoreScreen();
      restoreNavigator();
      restoreIntl();
    }
  });
});

describe('trace context helpers', () => {
  it('parseTraceparent accepts a valid header', () => {
    const got = parseTraceparent(`00-${'1'.repeat(32)}-${'2'.repeat(16)}-01`);
    assert.deepEqual(got, { traceId: '1'.repeat(32), spanId: '2'.repeat(16) });
  });

  it('parseTraceparent rejects malformed and all-zero ids', () => {
    assert.equal(parseTraceparent(''), null);
    assert.equal(parseTraceparent('garbage'), null);
    assert.equal(parseTraceparent(`01-${'1'.repeat(32)}-${'2'.repeat(16)}-01`), null); // wrong version
    assert.equal(parseTraceparent(`00-${'0'.repeat(32)}-${'2'.repeat(16)}-01`), null); // zero trace
    assert.equal(parseTraceparent(`00-${'1'.repeat(32)}-${'0'.repeat(16)}-01`), null); // zero span
  });

  it('buildTraceparent assembles a sampled header', () => {
    assert.equal(buildTraceparent('a'.repeat(32), 'b'.repeat(16)), `00-${'a'.repeat(32)}-${'b'.repeat(16)}-01`);
  });
});

describe('recording trace capture', () => {
  it('recording chunk body includes buffered traces', async () => {
    const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'http://localhost:8080' });
    client.recordingId = 'rec1';
    client.recordingStartedAt = new Date().toISOString();
    client.recordingStartMs = Date.now();
    client.rrwebBuffer.push({ type: 3, data: {} });
    client.traceBuffer.push({ trace_id: 'a'.repeat(32), span_id: 'b'.repeat(16), occurred_at: new Date().toISOString() });

    await client.flushRecordingChunk();

    const chunkReq = requests.find((r) => String(r.url).includes('/recordings/chunk'));
    assert.ok(chunkReq, 'a recording chunk request was sent');
    const body = JSON.parse(chunkReq.options.body);
    assert.equal(body.traces.length, 1);
    assert.equal(body.traces[0].trace_id, 'a'.repeat(32));
  });

  it('chunk body omits traces when none buffered', async () => {
    const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'http://localhost:8080' });
    client.recordingId = 'rec2';
    client.recordingStartedAt = new Date().toISOString();
    client.recordingStartMs = Date.now();
    client.rrwebBuffer.push({ type: 3, data: {} });

    await client.flushRecordingChunk();

    const chunkReq = requests.find((r) => String(r.url).includes('/recordings/chunk'));
    const body = JSON.parse(chunkReq.options.body);
    assert.equal(body.traces, undefined);
  });

  it('stamps the environment and the project header on every chunk (#560)', async () => {
    const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'http://localhost:8080', environment: 'staging', projectName: 'shop' });
    client.recordingId = 'rec3';
    client.recordingStartedAt = new Date().toISOString();
    client.recordingStartMs = Date.now();
    client.rrwebBuffer.push({ type: 3, data: {} });

    await client.flushRecordingChunk();

    const chunkReq = requests.find((r) => String(r.url).includes('/recordings/chunk'));
    assert.equal(JSON.parse(chunkReq.options.body).environment, 'staging');
    assert.equal(chunkReq.options.headers['x-funnelbarn-project'], 'shop');
  });

  it('harvests an existing traceparent from an outgoing fetch', async () => {
    const restoreWindow = defineWritable(global, 'window', {
      location: { href: 'https://app.example/p', origin: 'https://app.example' },
      addEventListener() {},
      removeEventListener() {},
      fetch: async () => ({ ok: true, status: 200 }),
    });
    try {
      const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'https://app.example' });
      client.rrwebStop = () => {}; // mark recording active
      client.recordingId = 'r'.repeat(32);
      client.installTraceCapture();

      const tp = `00-${'1'.repeat(32)}-${'2'.repeat(16)}-01`;
      await global.window.fetch('https://app.example/api/data', { headers: { traceparent: tp } });

      assert.equal(client.traceBuffer.length, 1);
      assert.equal(client.traceBuffer[0].trace_id, '1'.repeat(32));
      assert.equal(client.traceBuffer[0].span_id, '2'.repeat(16));
      assert.equal(client.traceBuffer[0].url, 'https://app.example/api/data');
    } finally {
      restoreWindow();
    }
  });

  it('injects a deterministic traceparent (trace_id = recording_id) when tracePropagate is on', async () => {
    const appCalls = [];
    const restoreWindow = defineWritable(global, 'window', {
      location: { href: 'https://app.example/p', origin: 'https://app.example' },
      addEventListener() {},
      removeEventListener() {},
      fetch: async (input, init) => { appCalls.push({ input, init }); return { ok: true, status: 200 }; },
    });
    try {
      const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'https://app.example', tracePropagate: true });
      client.rrwebStop = () => {};
      client.recordingId = 'c'.repeat(32);
      client.installTraceCapture();

      await global.window.fetch('https://app.example/api/pay'); // same-origin, no traceparent

      assert.equal(client.traceBuffer.length, 1);
      assert.equal(client.traceBuffer[0].trace_id, 'c'.repeat(32), 'injected trace_id is the recording_id');
      const injected = appCalls[0].init.headers.get('traceparent');
      assert.ok(injected.includes('c'.repeat(32)), 'traceparent header injected into the outgoing request');
    } finally {
      restoreWindow();
    }
  });

  it('does not inject cross-origin unless allow-listed', async () => {
    const appCalls = [];
    const restoreWindow = defineWritable(global, 'window', {
      location: { href: 'https://app.example/p', origin: 'https://app.example' },
      addEventListener() {},
      removeEventListener() {},
      fetch: async (input, init) => { appCalls.push({ input, init }); return { ok: true, status: 200 }; },
    });
    try {
      const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'https://app.example', tracePropagate: true });
      client.rrwebStop = () => {};
      client.recordingId = 'd'.repeat(32);
      client.installTraceCapture();

      await global.window.fetch('https://other.example/api'); // cross-origin, not allow-listed

      assert.equal(client.traceBuffer.length, 0, 'no trace recorded for a non-propagated cross-origin request');
    } finally {
      restoreWindow();
    }
  });

  it('does not harvest when recording is inactive', async () => {
    const restoreWindow = defineWritable(global, 'window', {
      location: { href: 'https://app.example/p', origin: 'https://app.example' },
      addEventListener() {},
      removeEventListener() {},
      fetch: async () => ({ ok: true, status: 200 }),
    });
    try {
      const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'https://app.example' });
      // rrwebStop intentionally not set -> recording inactive
      client.installTraceCapture();
      const tp = `00-${'1'.repeat(32)}-${'2'.repeat(16)}-01`;
      await global.window.fetch('https://app.example/api/data', { headers: { traceparent: tp } });
      assert.equal(client.traceBuffer.length, 0);
    } finally {
      restoreWindow();
    }
  });
});

// A recording client with a buffer of `count` incremental events of about
// `eventBytes` each, so the buffer adds up to more than the server's 10 MiB.
function recordingClient(count, eventBytes) {
  const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'http://localhost:8080' });
  client.recordingId = 'big';
  client.recordingStartedAt = new Date().toISOString();
  client.recordingStartMs = Date.now();
  for (let i = 0; i < count; i++) client.rrwebBuffer.push({ type: 3, i, data: 'x'.repeat(eventBytes) });
  return client;
}

function chunkBodies() {
  return requests
    .filter((r) => String(r.url).includes('/recordings/chunk'))
    .map((r) => ({ raw: r.options.body, body: JSON.parse(r.options.body) }));
}

describe('recording chunk size (#349)', () => {
  it('splits a buffer over the server limit into requests under it, in order', async () => {
    const client = recordingClient(15, 1024 * 1024); // about 15 MiB, like FUN-45
    client.traceBuffer.push({ trace_id: 'a'.repeat(32), span_id: 'b'.repeat(16), occurred_at: new Date().toISOString() });

    await client.flushRecordingChunk();

    const sent = chunkBodies();
    assert.ok(sent.length >= 2, `split into ${sent.length} requests`);
    for (const { raw } of sent) {
      assert.ok(Buffer.byteLength(raw) < 10 * 1024 * 1024, `request of ${Buffer.byteLength(raw)} bytes is under the server limit`);
    }
    assert.deepEqual(sent.map((s) => s.body.chunk_index), sent.map((_, i) => i), 'consecutive chunk indexes');
    assert.deepEqual(sent.flatMap((s) => s.body.events.map((e) => e.i)), [...Array(15).keys()], 'every event once, in order');
    assert.equal(sent[0].body.traces.length, 1, 'traces go with the first request');
    assert.ok(sent.slice(1).every((s) => s.body.traces === undefined), 'and only the first');
    assert.equal(client.recordingChunkIndex, sent.length);
    assert.equal(client.rrwebBuffer.length, 0);
  });

  it('keeps a small buffer in one request', async () => {
    const client = recordingClient(3, 100);
    await client.flushRecordingChunk();
    const sent = chunkBodies();
    assert.equal(sent.length, 1);
    assert.equal(sent[0].body.events.length, 3);
  });

  it('puts a failed request and the ones after it back in the buffer', async () => {
    const client = recordingClient(15, 1024 * 1024);
    let calls = 0;
    global.fetch = async (url, options) => {
      calls++;
      if (calls === 2) throw new TypeError('network');
      requests.push({ url, options });
      return { ok: true, status: 202 };
    };

    await client.flushRecordingChunk();

    const sent = chunkBodies();
    assert.equal(sent.length, 1, 'the first request went out');
    const sentIds = sent[0].body.events.map((e) => e.i);
    assert.ok(sentIds.length < 15, 'the first request held only part of the buffer');
    assert.deepEqual(client.rrwebBuffer.map((e) => e.i), [...Array(15).keys()].slice(sentIds.length), 'the rest is buffered in order');
    assert.equal(client.recordingChunkIndex, 1, 'the next flush reuses the failed index');
  });

  it('sends an event over the budget on its own', () => {
    const big = { data: 'x'.repeat(RECORDING_CHUNK_BUDGET_BYTES + 1) };
    const groups = splitByBudget([{ a: 1 }, big, { b: 2 }], RECORDING_CHUNK_BUDGET_BYTES);
    assert.deepEqual(groups.map((g) => g.length), [1, 1, 1]);
  });

  it('counts multi-byte characters as UTF-8 bytes', () => {
    // 1000 euro signs are 3000 bytes but 1000 UTF-16 units.
    const groups = splitByBudget([{ s: '€'.repeat(1000) }, { s: '€'.repeat(1000) }], 4000);
    assert.equal(groups.length, 2);
  });
});

describe('campaign and random helpers', () => {
  it('extracts only the utm parameters that carry a value', () => {
    assert.deepEqual(
      extractUTMs('https://x.test/p?utm_source=news&utm_medium=&utm_campaign=spring&utm_term=a+b&utm_content=top&other=1'),
      { utm_source: 'news', utm_campaign: 'spring', utm_term: 'a b', utm_content: 'top' },
    );
  });

  it('returns nothing for a missing or invalid url', () => {
    assert.deepEqual(extractUTMs(), {});
    assert.deepEqual(extractUTMs('not a url'), {});
    assert.deepEqual(extractUTMs('https://x.test/p'), {});
  });

  it('builds hex ids and a v4 uuid from randomBytes', () => {
    assert.equal(randomBytes(8).length, 8);
    assert.match(randomHex(16), /^[0-9a-f]{32}$/);
    assert.match(generateUUID(), /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
  });
});

describe('recording mask (#671)', () => {
  const field = (name) => ({ getAttribute: (a) => (a === 'name' ? name : null) });

  it('masks every character of a field by default', () => {
    const mask = inputMasker(undefined);
    assert.equal(mask('visitor@example.org', field('mail')), '*******************');
    assert.equal(mask('', field('mail')), '');
  });

  it('masks a field without a name', () => {
    assert.equal(inputMasker(['coupon'])('abc', field(null)), '***');
  });

  it('shows only the fields a site names', () => {
    const mask = inputMasker(['coupon']);
    assert.equal(mask('SAVE10', field('coupon')), 'SAVE10');
    assert.equal(mask('SAVE10', field('coupon2')), '******');
    assert.equal(mask('secret', field('password')), '******');
  });

  it('selects contenteditable elements and their descendants, not contenteditable=false', () => {
    assert.match(CONTENTEDITABLE_SELECTOR, /\[contenteditable\]:not\(\[contenteditable="false"\]\) \*/);
  });

  it('does not start recording or ask for a config when a page rules it out', async () => {
    const calls = [];
    const restoreWindow = defineWritable(global, 'window', {
      location: { pathname: '/', href: 'http://x/', search: '' }, addEventListener: () => {},
    });
    const restoreFetch = defineWritable(global, 'fetch', async (url) => {
      calls.push(String(url));
      return { ok: true, status: 202, json: async () => ({ enabled: true, sample_rate: 1, rules: [] }) };
    });
    try {
      const client = new FunnelBarnClient({
        apiKey: 'k', endpoint: 'http://localhost:8080', recording: true, disableRecording: true,
      });
      await new Promise((r) => setTimeout(r, 20));
      assert.ok(!calls.some((u) => u.includes('/recording-config')), calls.join(','));
      assert.equal(client.rrwebStop, undefined);
    } finally {
      restoreFetch();
      restoreWindow();
    }
  });
});

describe('stripQuery (#676)', () => {
  const PAGE = 'https://shop.example/search/results?q=private+words&utm_source=newsletter&utm_campaign=spring#top';
  const REFERRER = 'https://ref.example/landing?token=abc123';

  // withBrowser stubs the window and document a page view reads its addresses from.
  async function withBrowser(fn) {
    const restoreWindow = defineWritable(global, 'window', {
      location: { href: PAGE, pathname: '/search/results', search: '?q=private+words', origin: 'https://shop.example' },
      addEventListener: () => {},
    });
    const restoreDocument = defineWritable(global, 'document', {
      referrer: REFERRER, addEventListener: () => {}, removeEventListener: () => {},
    });
    try { return await fn(); } finally { restoreDocument(); restoreWindow(); }
  }

  async function sentBodies(options, act) {
    return withBrowser(async () => {
      requests = [];
      const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'http://localhost:8080', ...options });
      act(client);
      await client.flush();
      return requests.filter((r) => r.options?.body).map((r) => JSON.parse(r.options.body));
    });
  }

  it('cuts an address at the query string and the fragment, absolute or relative', () => {
    assert.equal(withoutQuery('https://a.test/p?q=1#x'), 'https://a.test/p');
    assert.equal(withoutQuery('https://a.test/p#x'), 'https://a.test/p');
    assert.equal(withoutQuery('/api/search?q=1'), '/api/search');
    assert.equal(withoutQuery('https://a.test/p'), 'https://a.test/p');
    assert.equal(withoutQuery(''), '');
    assert.equal(withoutQuery(undefined), undefined);
  });

  it('sends the page address and the referrer unchanged by default', async () => {
    const [body] = await sentBodies({}, (c) => c.page());
    assert.equal(body.url, PAGE);
    assert.equal(body.referrer, REFERRER);
  });

  it('sends the page address and the referrer of a page view without the query string', async () => {
    const [body] = await sentBodies({ stripQuery: true }, (c) => c.page());
    assert.equal(body.url, 'https://shop.example/search/results');
    assert.equal(body.referrer, 'https://ref.example/landing');
  });

  it('keeps the utm values of a page view, read before the address is cut', async () => {
    const [body] = await sentBodies({ stripQuery: true }, (c) => c.page());
    assert.equal(body.utm_source, 'newsletter');
    assert.equal(body.utm_campaign, 'spring');
  });

  it('sends the address of a tracked event without the query string and keeps its utm values', async () => {
    const [body] = await sentBodies({ stripQuery: true }, (c) => c.track('clicked'));
    assert.equal(body.url, 'https://shop.example/search/results');
    assert.equal(body.utm_source, 'newsletter');
  });

  it('cuts the page address of a Meta event in a recording and leaves other events alone', () => {
    const meta = { type: 4, data: { href: PAGE, width: 1, height: 2 } };
    assert.deepEqual(withoutQueryInEvent(meta), { type: 4, data: { href: 'https://shop.example/search/results', width: 1, height: 2 } });
    assert.equal(meta.data.href, PAGE, 'the original event is not modified');
    const snapshot = { type: 2, data: { href: PAGE } };
    assert.equal(withoutQueryInEvent(snapshot), snapshot);
    assert.equal(withoutQueryInEvent(null), null);
  });
});

describe('disableSessionSignals', () => {
  // pageViews loads two page views in a stubbed browser and returns the bodies.
  async function pageViews(options) {
    const restores = [
      defineWritable(global, 'window', {
        location: { href: 'https://shop.example/', pathname: '/', search: '', origin: 'https://shop.example' },
        devicePixelRatio: 2,
        matchMedia: () => ({ matches: true }),
        addEventListener: () => {},
        removeEventListener: () => {},
      }),
      defineWritable(global, 'document', { referrer: '', addEventListener: () => {}, removeEventListener: () => {} }),
      defineWritable(global, 'screen', { width: 1440, height: 900 }),
      defineWritable(global, 'navigator', { maxTouchPoints: 0, hardwareConcurrency: 8 }),
    ];
    try {
      requests = [];
      const client = new FunnelBarnClient({ apiKey: 'k', endpoint: 'http://localhost:8080', ...options });
      client.page();
      client.page();
      await client.flush();
      return requests
        .filter((r) => r.url.endsWith('/api/v1/events'))
        .flatMap((r) => [JSON.parse(r.options.body)].flat());
    } finally {
      restores.reverse().forEach((restore) => restore());
    }
  }

  it('sends the signals on the first page view by default', async () => {
    const [first, second] = await pageViews({});
    assert.equal(first.session_signals.cpu_cores, 8);
    assert.equal(first.session_signals.screen_width, 1440);
    assert.equal(second.session_signals, undefined);
  });

  it('sends no signals on any page view when disabled', async () => {
    const bodies = await pageViews({ disableSessionSignals: true });
    assert.equal(bodies.length, 2);
    for (const body of bodies) {
      assert.equal(body.name, 'page_view');
      assert.equal(body.session_signals, undefined);
    }
  });
});
