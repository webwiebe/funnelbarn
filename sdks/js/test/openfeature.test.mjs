import { test, describe, afterEach } from "node:test";
import assert from "node:assert/strict";
import { OpenFeature, ClientProviderEvents } from "@openfeature/web-sdk";
import { FunnelBarnProvider, FAILURE_TTL_MS } from "../dist/esm/openfeature.js";

// A stand-in for FunnelBarn's POST /api/v1/evaluate. `flags` maps a flag key to
// the wire answer; `requests` records every call.
function fakeServer(flags, { delay = 0, status = 200 } = {}) {
  const requests = [];
  const fetch = async (url, init) => {
    const body = JSON.parse(init.body);
    requests.push({ url, init, body });
    if (delay) {
      await new Promise((resolve, reject) => {
        const timer = setTimeout(resolve, delay);
        init.signal.addEventListener("abort", () => {
          clearTimeout(timer);
          reject(new Error("aborted"));
        });
      });
    }
    const answer = flags[body.flag_key] ?? {
      flag_key: body.flag_key, value: body.default_value, reason: "ERROR", error_code: "FLAG_NOT_FOUND",
    };
    return { ok: status === 200, status, json: async () => answer };
  };
  return { fetch, requests };
}

const served = (value, variant = "v") => ({ value, variant, reason: "SPLIT" });
const settle = () => new Promise((resolve) => setTimeout(resolve, 10));

function provider(server, extra = {}) {
  return new FunnelBarnProvider({
    apiKey: "ingest-key", endpoint: "https://fb.example/", projectName: "site", fetch: server.fetch, ...extra,
  });
}

describe("FunnelBarnProvider (#675)", () => {
  afterEach(async () => {
    await OpenFeature.clearProviders();
    await OpenFeature.setContext({});
  });

  test("flags named up front are ready before the first read, for every value type", async () => {
    const server = fakeServer({
      b: served(true, "on"), s: served("blue"), n: served(7), o: served({ limit: 3 }),
    });
    await OpenFeature.setProviderAndWait(
      provider(server, { flags: { b: false, s: "red", n: 0, o: {} } }),
    );
    const client = OpenFeature.getClient();

    assert.equal(client.getBooleanValue("b", false), true);
    assert.equal(client.getStringValue("s", "red"), "blue");
    assert.equal(client.getNumberValue("n", 0), 7);
    assert.deepEqual(client.getObjectValue("o", {}), { limit: 3 });
    const details = client.getBooleanDetails("b", false);
    assert.equal(details.variant, "on");
    assert.equal(details.reason, "SPLIT");
    assert.equal(server.requests.length, 4, "one lookup per flag, however often it is read");
  });

  test("sends the key and project headers, the targeting key and the default", async () => {
    const server = fakeServer({ b: served(true) });
    await OpenFeature.setContext({ targetingKey: "user-42", plan: "pro" });
    await OpenFeature.setProviderAndWait(provider(server, { flags: { b: false } }));

    const [request] = server.requests;
    assert.equal(request.url, "https://fb.example/api/v1/evaluate");
    assert.equal(request.init.headers["x-funnelbarn-api-key"], "ingest-key");
    assert.equal(request.init.headers["x-funnelbarn-project"], "site");
    assert.equal(request.init.credentials, "omit");
    assert.equal(request.body.flag_key, "b");
    assert.equal(request.body.default_value, false);
    assert.equal(request.body.context.targetingKey, "user-42");
    assert.equal(request.body.context.plan, "pro");
  });

  test("a flag not loaded yet answers the default, then announces the value", async () => {
    const server = fakeServer({ late: served(true, "on") });
    await OpenFeature.setProviderAndWait(provider(server));
    const client = OpenFeature.getClient();

    const changed = new Promise((resolve) =>
      client.addHandler(ClientProviderEvents.ConfigurationChanged, resolve));
    assert.equal(client.getBooleanValue("late", false), false);
    assert.equal(client.getBooleanDetails("late", false).reason, "DEFAULT");

    const event = await changed;
    assert.deepEqual(event.flagsChanged, ["late"]);
    assert.equal(client.getBooleanValue("late", false), true);
    assert.equal(server.requests.length, 1, "reads while the lookup is in flight share it");
  });

  test("an unknown flag gives the default and FLAG_NOT_FOUND", async () => {
    const server = fakeServer({});
    await OpenFeature.setProviderAndWait(provider(server, { flags: { nope: true } }));
    const details = OpenFeature.getClient().getBooleanDetails("nope", true);
    assert.equal(details.value, true);
    assert.equal(details.errorCode, "FLAG_NOT_FOUND");
    assert.equal(details.reason, "ERROR");
  });

  test("a value of the wrong type gives the default and TYPE_MISMATCH", async () => {
    const server = fakeServer({ s: served("blue"), n: served(1), o: served("text") });
    await OpenFeature.setProviderAndWait(provider(server, { flags: { s: "", n: 0, o: {} } }));
    const client = OpenFeature.getClient();

    for (const details of [
      client.getBooleanDetails("s", true),
      client.getStringDetails("n", "dflt"),
      client.getNumberDetails("s", 9),
      client.getObjectDetails("o", { a: 1 }),
    ]) {
      assert.equal(details.errorCode, "TYPE_MISMATCH");
      assert.equal(details.reason, "ERROR");
    }
    assert.equal(client.getStringValue("n", "dflt"), "dflt");
    assert.equal(client.getNumberValue("s", 9), 9);
  });

  test("a server that is down gives the default, and is not asked again at once", async () => {
    const server = fakeServer({ b: served(true) }, { status: 503 });
    await OpenFeature.setProviderAndWait(provider(server, { flags: { b: false } }));
    const client = OpenFeature.getClient();

    for (let i = 0; i < 5; i++) {
      const details = client.getBooleanDetails("b", false);
      assert.equal(details.value, false);
      assert.equal(details.errorCode, "GENERAL");
    }
    assert.equal(server.requests.length, 1);
    assert.ok(FAILURE_TTL_MS > 0);
  });

  test("a slow server is cut off at the timeout and never fails the page", async () => {
    const server = fakeServer({ b: served(true) }, { delay: 5000 });
    const started = Date.now();
    await OpenFeature.setProviderAndWait(provider(server, { flags: { b: false }, timeoutMs: 50 }));
    assert.ok(Date.now() - started < 1500, "setProviderAndWait waited for the slow server");
    assert.equal(OpenFeature.getClient().getBooleanValue("b", false), false);
  });

  test("a network error gives the default", async () => {
    const fetch = async () => { throw new TypeError("Failed to fetch"); };
    await OpenFeature.setProviderAndWait(
      new FunnelBarnProvider({ apiKey: "k", endpoint: "https://fb.example", fetch, flags: { b: true } }),
    );
    const details = OpenFeature.getClient().getBooleanDetails("b", true);
    assert.equal(details.value, true);
    assert.equal(details.errorCode, "GENERAL");
  });

  test("a new context loads the flags again with the new targeting key", async () => {
    const server = fakeServer({ b: served(true) });
    await OpenFeature.setContext({ targetingKey: "one" });
    await OpenFeature.setProviderAndWait(provider(server, { flags: { b: false } }));
    assert.equal(server.requests.length, 1);

    await OpenFeature.setContext({ targetingKey: "two" });
    assert.equal(server.requests.length, 2);
    assert.equal(server.requests[1].body.context.targetingKey, "two");
    assert.equal(OpenFeature.getClient().getBooleanValue("b", false), true);
  });

  test("it keeps nothing in browser storage", async () => {
    const touched = [];
    const spy = new Proxy({}, { get: (_, name) => { touched.push(String(name)); return () => null; } });
    globalThis.localStorage = spy;
    globalThis.sessionStorage = spy;
    try {
      const server = fakeServer({ b: served(true) });
      await OpenFeature.setProviderAndWait(provider(server, { flags: { b: false } }));
      OpenFeature.getClient().getBooleanValue("b", false);
      await settle();
    } finally {
      delete globalThis.localStorage;
      delete globalThis.sessionStorage;
    }
    assert.deepEqual(touched, []);
  });
});
