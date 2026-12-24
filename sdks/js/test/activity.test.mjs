import { describe, it, beforeEach, afterEach, mock } from 'node:test';
import assert from 'node:assert/strict';
import { FunnelBarnClient } from '../dist/esm/index.js';

// page is a browser just large enough for the SDK: listeners that can be fired,
// a document twice as high as the window, and a clock the test moves.
function page() {
  const listeners = {};
  const on = (type, fn) => { (listeners[type] ??= []).push(fn); };
  const originals = {};
  const set = (key, value) => {
    originals[key] = Object.getOwnPropertyDescriptor(global, key);
    Object.defineProperty(global, key, { value, writable: true, configurable: true });
  };
  set('window', {
    location: { href: 'https://www.shop.example/a', hostname: 'www.shop.example', origin: 'https://www.shop.example' },
    scrollY: 0,
    addEventListener: on,
    removeEventListener: () => {},
    matchMedia: () => ({ matches: false }),
  });
  set('document', {
    hidden: false,
    referrer: '',
    documentElement: { scrollHeight: 2000, clientHeight: 500 },
    addEventListener: on,
    removeEventListener: () => {},
  });
  const sent = [];
  set('fetch', async (url, options) => {
    if (url.endsWith('/api/v1/events')) sent.push(JSON.parse(options.body));
    return { ok: true, status: 202, json: async () => ({}) };
  });
  return {
    sent,
    named: (name) => sent.filter((e) => e.name === name),
    fire: (type, event = {}) => { for (const fn of listeners[type] ?? []) fn(event); },
    hide(hidden) { global.document.hidden = hidden; this.fire('visibilitychange'); },
    restore() {
      for (const [key, value] of Object.entries(originals)) {
        if (value) Object.defineProperty(global, key, value);
        else delete global[key];
      }
    },
  };
}

function link(protocol, hostname, pathname) {
  const a = { protocol, hostname, host: hostname, pathname };
  return { button: 0, target: { closest: () => a } };
}

function form(attributes) {
  const element = { getAttribute: (n) => attributes[n] ?? null, matches: (s) => s === 'form' };
  return element;
}

function field(owner) {
  return { target: { matches: (s) => s.includes('input'), closest: () => owner } };
}

describe('page activity', () => {
  let browser;
  let now;

  beforeEach(() => {
    now = 1_000_000;
    mock.method(Date, 'now', () => now);
    browser = page();
  });
  afterEach(() => {
    browser.restore();
    mock.restoreAll();
  });

  function start(options) {
    const client = new FunnelBarnClient({
      apiKey: 'k', endpoint: 'https://f.example', disableRecording: true, flushInterval: 1e9, ...options,
    });
    client.page();
    return client;
  }

  it('reports scroll depth, visible time and clicks when the page is hidden', () => {
    start();
    global.window.scrollY = 1000;
    browser.fire('scroll');
    global.window.scrollY = 0;
    browser.fire('click', { target: { closest: () => null } });
    now += 8000;
    browser.hide(true);

    const [left] = browser.named('web_vitals');
    assert.equal(left.properties.scroll_depth, 75);
    assert.equal(left.properties.visible_ms, 8000);
    assert.equal(left.properties.clicks, 1);
    assert.equal(left.page_view_id, browser.named('page_view')[0].page_view_id);
    assert.equal(left.session_id, browser.named('page_view')[0].session_id);
  });

  it('does not count hidden time, and reports again only when enough was added', () => {
    start();
    now += 3000;
    browser.hide(true);
    now += 60_000;
    browser.hide(false);
    now += 1000;
    browser.hide(true);
    assert.equal(browser.named('web_vitals').length, 1);

    browser.hide(false);
    now += 6000;
    browser.fire('beforeunload');
    const reports = browser.named('web_vitals');
    assert.equal(reports.length, 2);
    assert.equal(reports[1].properties.visible_ms, 10_000);
  });

  it('reports the view a single-page site leaves and starts counting again', () => {
    const client = start();
    browser.fire('click', { target: { closest: () => null } });
    client.page();
    browser.hide(true);

    const views = browser.named('page_view');
    const reports = browser.named('web_vitals');
    assert.deepEqual(reports.map((r) => r.page_view_id), views.map((v) => v.page_view_id));
    assert.deepEqual(reports.map((r) => r.properties.clicks), [1, 0]);
  });

  it('reports links that leave the site, without their query', () => {
    start();
    browser.fire('click', link('https:', 'jobs.example', '/apply'));
    browser.fire('click', link('https:', 'shop.example', '/b'));
    browser.fire('click', link('mailto:', '', 'someone@shop.example'));
    browser.fire('auxclick', { ...link('http:', 'other.example', '/'), button: 1 });
    browser.fire('auxclick', { ...link('http:', 'menu.example', '/'), button: 2 });

    assert.deepEqual(browser.named('click_out').map((e) => e.properties.destination),
      ['jobs.example/apply', 'mailto', 'other.example/']);
  });

  it('reports a form once when it is started and each time it is submitted', async () => {
    const client = start();
    const signup = form({ id: 'signup' });
    browser.fire('focusin', field(signup));
    browser.fire('focusin', field(signup));
    browser.fire('submit', { target: signup });
    browser.fire('submit', { target: form({ action: '/subscribe?email=a@b.example' }) });
    await client.flush();

    assert.deepEqual(browser.named('form_start').map((e) => e.properties), [{ form: 'signup' }]);
    assert.deepEqual(browser.named('form_submit').map((e) => e.properties.form), ['signup', '/subscribe']);
  });

  it('sends nothing of what is switched off', async () => {
    const client = start({ disableActivity: true, disableClickOuts: true, disableFormTracking: true });
    browser.fire('click', link('https:', 'jobs.example', '/apply'));
    browser.fire('focusin', field(form({ id: 'signup' })));
    browser.fire('submit', { target: form({ id: 'signup' }) });
    now += 8000;
    browser.hide(true);
    await client.flush();

    assert.deepEqual(browser.sent.map((e) => e.name), ['page_view']);
  });
});
