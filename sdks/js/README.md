# @funnelbarn/js

Browser + Node.js SDK for [FunnelBarn](https://github.com/wiebe-xyz/funnelbarn) — self-hosted web analytics.

## Installation

```bash
npm install https://github.com/webwiebe/funnelbarn/releases/download/funnelbarn-js-v1.5.0/funnelbarn-js-1.5.0.tgz
```

The package is not on the npm registry. Each version is released as a
tarball on a GitHub release tagged `funnelbarn-js-vX.Y.Z`; swap the version
in the URL for a newer one from the
[releases page](https://github.com/webwiebe/funnelbarn/releases).

Or load the CDN script tag — auto-tracks page views on init, no install step:

```html
<script src="https://funnelbarn.wiebe.xyz/sdk.js"
  data-api-key="<your-key>"
  data-project-name="<your-slug>"
  defer></script>
```

`sdk.js` holds no session recorder. When a recording starts it adds
`sdk-recorder.js` from the same folder (or the FunnelBarn endpoint), and a
bundler splits the recorder of the npm package into its own chunk.

## Usage (browser)

```html
<script type="module">
  import { FunnelBarnClient } from '@funnelbarn/js';

  const analytics = new FunnelBarnClient({
    apiKey: 'your-api-key',
    endpoint: 'https://funnelbarn.example.com',
    projectName: 'my-website',
  });

  // Auto-detect URL and referrer from window.location
  analytics.page();

  // Track custom events
  document.querySelector('#signup-btn').addEventListener('click', () => {
    analytics.track('signup_click', { plan: 'pro' });
  });
</script>
```

## Usage (Node.js)

```typescript
import { FunnelBarnClient } from '@funnelbarn/js';

const analytics = new FunnelBarnClient({
  apiKey: process.env.FUNNELBARN_API_KEY!,
  endpoint: process.env.FUNNELBARN_ENDPOINT!,
  projectName: 'my-api',
});

analytics.track('api_request', { route: '/users', status: 200 });
await analytics.flush();
```

## OpenFeature (feature flags in the browser)

`@funnelbarn/js/openfeature` is a provider for the official
[OpenFeature web SDK](https://openfeature.dev/docs/reference/sdks/client/web/).
It is a separate entry point, so `/sdk.js` and the main package do not grow for
sites without flags. Install the web SDK next to it:

```bash
npm install @openfeature/web-sdk @openfeature/core
```

```typescript
import { OpenFeature } from '@openfeature/web-sdk';
import { FunnelBarnProvider } from '@funnelbarn/js/openfeature';

await OpenFeature.setContext({ targetingKey: visitorId });
await OpenFeature.setProviderAndWait(
  new FunnelBarnProvider({
    apiKey: 'your-ingest-key',           // the public ingest key, nothing else
    endpoint: 'https://funnelbarn.yourdomain.com',
    projectName: 'my-website',
    flags: { 'new-checkout': false },    // loaded before the first render
  }),
);

const client = OpenFeature.getClient();
if (client.getBooleanValue('new-checkout', false)) {
  // the new checkout
}
```

| Option | Default | Meaning |
|---|---|---|
| `apiKey`, `endpoint` | required | the same public ingest key and base URL as the analytics SDK |
| `projectName` | none | sent as `x-funnelbarn-project` |
| `flags` | none | flags to load up front, each with the default the page uses |
| `timeoutMs` | 2000 | the longest one lookup may take |
| `flagKind` | none | `"experiment"` or `"config"`: what a flag unknown to the server is registered as |

How it behaves:

- **The default always wins on failure.** A timeout, an outage, an unknown flag
  or a value of the wrong type gives your default plus an OpenFeature error code
  (`FLAG_NOT_FOUND`, `TYPE_MISMATCH` or `GENERAL`). FunnelBarn being down delays
  nothing beyond `timeoutMs`, and a failed lookup is not repeated for 30 seconds.
- **The web SDK reads flags synchronously**, so the provider answers from memory.
  A flag that is not loaded yet answers your default at once, loads in the
  background and then emits `PROVIDER_CONFIGURATION_CHANGED`, which re-renders
  the OpenFeature React hooks. List the flags a page needs in `flags` to have
  their values before the first render.
- **The targeting key travels with the lookup.** The server buckets on it and
  records the exposure once per lookup. The provider looks a flag up once per
  context, however often the page reads it.
- **Changing the context** with `OpenFeature.setContext` loads the listed flags
  again for the new context.
- **Nothing is stored in the browser.** No localStorage, sessionStorage or
  cookies; the values live in memory until the page closes or the context changes.
- **Values refresh on reload or on a context change.** A config flag changed in the
  dashboard reaches an open page at the next one.

## API

### `new FunnelBarnClient(options)`

| Option | Type | Default | Description |
|---|---|---|---|
| `apiKey` | `string` | required | API key |
| `endpoint` | `string` | required | FunnelBarn server URL |
| `projectName` | `string` | — | Project identifier |
| `flushInterval` | `number` | `5000` | Flush interval in ms |
| `sessionTimeout` | `number` | `1800000` | Session idle timeout in ms |
| `sessionMaxAge` | `number` | `86400000` | Hard cap on session lifetime in ms, regardless of activity |
| `disableRecording` | `boolean` | `false` | Rule recording out on this page, whatever the server config says. Script tag: `data-no-recording` |
| `stripQuery` | `boolean` | `false` | Send addresses without query string and fragment. Script tag: `data-strip-query` |
| `disableSessionSignals` | `boolean` | `false` | Send no device or preference details with page views. Script tag: `data-no-session-signals` |
| `disableActivity` | `boolean` | `false` | Send no scroll depth, visible time or click count. Script tag: `data-no-activity` |
| `disableClickOuts` | `boolean` | `false` | Do not report links that lead off the site. Script tag: `data-no-click-outs` |
| `disableFormTracking` | `boolean` | `false` | Do not report that a form was started or submitted. Script tag: `data-no-form-tracking` |
| `recordUnmaskInputs` | `string[]` | `[]` | Field names a recording may show readable; every other input is masked |
| `useSessionStorage` | `boolean` | `false` | Keep the session in `sessionStorage` instead of `localStorage`, so it ends with the tab (see below) |

#### Recording and typed text

A session recording masks every input, textarea and select (one asterisk per
character) and the text of `contenteditable` elements. Name the fields a
recording may show with `recordUnmaskInputs: ['coupon']`. Set
`disableRecording: true`, or add `data-no-recording` to the script tag, to rule
recording out on a page: it never starts, whatever the server config says.
Version 1.1.0 and earlier masked only password fields.

#### Leaving out device details

The first page view of a load carries the screen size, pixel ratio, touch, CPU
core count, dark mode, reduced motion and time zone. Set
`disableSessionSignals: true`, or add `data-no-session-signals` to the script
tag, to send none of them. Web vitals are still sent.

#### Page activity

From 1.7.0 the `web_vitals` event of a view carries scroll depth, visible time
and the number of clicks. Links to another host send `click_out`, and forms
send `form_start` and `form_submit`. Nothing typed is read. Each of the three
has its own switch above.

#### Addresses without the query string

Set `stripQuery: true`, or add `data-strip-query` to the script tag, to cut every
address at the first `?` or `#`: the page and referrer on events, the page of a
recording chunk, the location inside a recording and the URLs of linked
requests. `utm_*` values are read first, so they keep working. Text the page
shows itself (a title, a heading) and your own `properties` are not touched.

#### Sessions that end with the tab

By default the session ID lives in `localStorage`: every tab of the site shares
it, and it lasts until the idle timeout or the max age. Set
`useSessionStorage: true` to keep the ID, its expiry and its start time in
`sessionStorage` instead:

```ts
new FunnelBarnClient({ apiKey, endpoint, useSessionStorage: true })
```

The session then ends when the tab closes, and after the idle timeout or max
age as before. Nothing about the session is written to `localStorage`, and a
session an earlier version left there is removed. Without `sessionStorage`, or
when the browser blocks it, events carry no session ID, as they do today without
`localStorage`.

A new tab counts as a new session. Reports that depend on a session spanning
tabs change: a visitor who opens a second tab is no longer "Returning" within
that visit, and a funnel whose steps happen in different tabs does not connect
them.

### `analytics.page(properties?)`

Track a page view. Auto-detects URL and referrer from `window.location` in browsers.

### `analytics.track(name, properties?)`

Track a custom event.

### `analytics.identify(userId)`

Associate events with a user ID (hashed server-side).

### `analytics.flush()`

Flush all queued events immediately. Returns a Promise.
