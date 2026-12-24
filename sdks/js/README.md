# @funnelbarn/js

Browser + Node.js SDK for [FunnelBarn](https://github.com/wiebe-xyz/funnelbarn) — self-hosted web analytics.

## Installation

```bash
npm install https://github.com/webwiebe/funnelbarn/releases/download/funnelbarn-js-v1.3.0/funnelbarn-js-1.3.0.tgz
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
| `recordUnmaskInputs` | `string[]` | `[]` | Field names a recording may show readable; every other input is masked |
| `useSessionStorage` | `boolean` | `false` | Keep the session in `sessionStorage` instead of `localStorage`, so it ends with the tab (see below) |

#### Recording and typed text

A session recording masks every input, textarea and select (one asterisk per
character) and the text of `contenteditable` elements. Name the fields a
recording may show with `recordUnmaskInputs: ['coupon']`. Set
`disableRecording: true`, or add `data-no-recording` to the script tag, to rule
recording out on a page: it never starts, whatever the server config says.
Version 1.1.0 and earlier masked only password fields.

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
