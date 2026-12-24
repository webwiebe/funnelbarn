---
title: JavaScript SDK (Browser)
description: Auto page views, custom events, and identify in the browser with the FunnelBarn JS SDK.
order: 4
---

# JavaScript SDK — Browser

The `@funnelbarn/js` package works in all modern browsers (and Node.js — see the [Node.js guide](/docs/sdk-node)). It auto-tracks page views, manages sessions in `localStorage`, and provides a simple API for custom events and user identification.

## Installation

### Script tag (recommended)

Load the SDK from your FunnelBarn instance's built-in path:

```html
<script src="https://funnelbarn.example.com/sdk.js"
        data-api-key="your-ingest-api-key"
        data-project-name="my-website"
        data-environment="production" defer></script>
```

The SDK auto-initialises from `data-api-key`, infers the endpoint from the script's `src` URL, and exposes a global `funnelbarn` object with `track()`, `page()`, and `identify()` methods.

`sdk.js` is about 6 KB gzip. The session recorder is a second file, `sdk-recorder.js` (about 55 KB gzip), which `sdk.js` adds to the page only when a recording starts: recording is on and the page does not set `data-no-recording`. It is loaded from the folder `sdk.js` came from, then from the FunnelBarn endpoint. A page with a script nonce passes it on to the second tag. In the npm package a bundler splits the recorder into its own chunk the same way.

### npm / yarn / pnpm

```bash
npm install https://github.com/webwiebe/funnelbarn/releases/download/funnelbarn-js-v1.7.0/funnelbarn-js-1.7.0.tgz
```

The package is not on the npm registry. Each version is released as a
tarball on a GitHub release tagged `funnelbarn-js-vX.Y.Z`; swap the version
in the URL for a newer one from the
[releases page](https://github.com/webwiebe/funnelbarn/releases).


## Usage with a bundler

```typescript
import { FunnelBarnClient } from '@funnelbarn/js';

const analytics = new FunnelBarnClient({
  apiKey: 'your-ingest-api-key',
  endpoint: 'https://funnelbarn.example.com',
  projectName: 'my-website',   // optional but recommended
  environment: 'production',   // tags every event; filter by it in the dashboard
});

// Track current page view (auto-reads window.location and document.referrer)
analytics.page();
```

### Options

| Option | Type | Default | Description |
|---|---|---|---|
| `apiKey` | `string` | required | Your ingest API key (see [API keys](#api-keys)) |
| `endpoint` | `string` | required | Full URL of your FunnelBarn instance |
| `projectName` | `string` | — | Project identifier sent as `x-funnelbarn-project` header (events only; not used for recording) |
| `flushInterval` | `number` | `5000` | How often (ms) the event queue is flushed |
| `sessionTimeout` | `number` | `1800000` | Session idle timeout in ms (default 30 min) |
| `sessionMaxAge` | `number` | `86400000` | Hard cap on session lifetime in ms, regardless of activity (default 24 h) |
| `useSessionStorage` | `boolean` | `false` | Keep the session in `sessionStorage` instead of `localStorage`, so it ends with the tab |
| `recording` | `boolean` | `false` | Enable session recording immediately on init (server config can also enable it) |
| `recordingChunkMs` | `number` | `10000` | How often (ms) a recording chunk is flushed to the server |
| `disableRecording` | `boolean` | `false` | Rule recording out on this page: it never starts, whatever the server config says. Script tag: `data-no-recording` |
| `stripQuery` | `boolean` | `false` | Send addresses without query string and fragment. Script tag: `data-strip-query` |
| `disableSessionSignals` | `boolean` | `false` | Send no device or preference details with page views (see below). Script tag: `data-no-session-signals` |
| `disableActivity` | `boolean` | `false` | Send no scroll depth, visible time or click count. Script tag: `data-no-activity` |
| `disableClickOuts` | `boolean` | `false` | Do not report links that lead off the site. Script tag: `data-no-click-outs` |
| `disableFormTracking` | `boolean` | `false` | Do not report that a form was started or submitted. Script tag: `data-no-form-tracking` |
| `recordUnmaskInputs` | `string[]` | `[]` | Field names (`name` attribute) a recording may show readable; every other field stays masked |
| `recordInclude` | `string[]` | — | URL path glob patterns to always record (e.g. `['/checkout/**']`) |
| `recordExclude` | `string[]` | — | URL path glob patterns to never record (e.g. `['/admin/**']`) |

## Tracking page views

```javascript
// Auto-detect URL and referrer from window.location
analytics.page();

// Pass extra properties
analytics.page({ variant: 'dark-theme' });
```

The SDK extracts UTM parameters from the current URL automatically (`utm_source`, `utm_medium`, `utm_campaign`, `utm_term`, `utm_content`).

## Tracking custom events

```javascript
analytics.track('signup_click', { plan: 'pro', source: 'hero_cta' });
analytics.track('checkout_started', { cart_value: 99.00 });
analytics.track('video_played', { video_id: 'intro-tour', duration_seconds: 120 });
```

## Identifying users

Call `identify` with a user ID before tracking events to associate them with a specific user. The ID is hashed server-side before storage — the raw value is never persisted.

```javascript
// After login
analytics.identify('user-123');

// All subsequent track() and page() calls carry this user ID
analytics.track('dashboard_viewed');
```

To clear the identity (e.g. on logout):

```javascript
analytics.identify('');
```

## Sessions

The SDK generates a random session ID and stores it in `localStorage` under `funnelbarn_sid`. A new session ID is created when either bound is reached: the `sessionTimeout` idle period passes with no events, or the session reaches `sessionMaxAge` counted from when it started. The second bound matters for pages that never go quiet — a kiosk, a dashboard left open, anything with a polling heartbeat — because the idle window slides forward on every event and would otherwise never expire.

With `useSessionStorage: true` the ID, its expiry and its start time live in `sessionStorage` under the same keys, so the session also ends with the tab and a new tab starts a new session. Nothing about the session is written to `localStorage`, and a session an earlier version left there is removed. Without `sessionStorage`, or when the browser blocks it, events carry no session ID. Reports that span tabs change: a visitor's second tab is no longer "Returning" within the visit, and a funnel whose steps happen in different tabs does not connect them.

If a client sends no session ID at all, the server derives an anonymous one from the visitor's IP prefix, user agent, project, and a 30-minute time window. It is a fallback: it cannot tell two visitors behind one NAT apart, and it splits a visit that straddles a window boundary into two sessions. Send your own session ID for accurate session counts.

The session ID is sent with every event so FunnelBarn can group page views and custom events into sessions without requiring cookies.

## Flushing manually

The queue is flushed automatically every `flushInterval` ms and on `beforeunload`. To force a flush (e.g. before a redirect):

```javascript
await analytics.flush();
```

## Single-page applications (SPA)

For client-side routers (React Router, Next.js, Vue Router, etc.), call `analytics.page()` each time the route changes:

```javascript
// React Router example
import { useEffect } from 'react';
import { useLocation } from 'react-router-dom';

function Analytics() {
  const location = useLocation();
  useEffect(() => {
    analytics.page();
  }, [location]);
  return null;
}
```

## Session Recording

FunnelBarn can record user sessions with rrweb and replay them in the dashboard.

### API keys

> **Important:** session recording requires a **project-scoped API key** — the
> key shown on your project's settings page. The global `FUNNELBARN_API_KEY`
> (the env-var key used for self-hosting) is not bound to any project and will
> be rejected with a `401` when the SDK tries to send recording chunks.
>
> If you are integrating two barns (e.g. bugbarn sending recordings to
> funnelbarn), set the cross-barn env var (`BUGBARN_FUNNELBARN_API_KEY` etc.)
> to the **project-scoped key** from the funnelbarn project settings page, not
> the global `FUNNELBARN_API_KEY`.

### Enabling recording

A page records when the project's recording setting is on and the sample roll passes. This holds with or without `data-recording="true"` or `recording: true`. The client setting starts recording before the server config responds. Only the server setting stops it. A page with neither the client setting nor the project setting does not record.

Turn it on in one of two ways:

**Option A — enable in the dashboard** (recommended): Go to your project's Settings → Session Recording and toggle recording on. The SDK fetches this setting on init via `GET /api/v1/recording-config` and starts recording automatically.

**Option B — enable in the SDK init:**

```javascript
const analytics = new FunnelBarnClient({
  apiKey: 'your-project-scoped-api-key',
  endpoint: 'https://funnelbarn.example.com',
  recording: true,
});
```

### Script-tag usage with recording

```html
<script src="https://funnelbarn.example.com/sdk.js"
        data-api-key="your-project-scoped-api-key" defer></script>
```

Add `data-recording="true"` to start recording before the server config responds, or enable it from the project settings in the dashboard.

### Filtering which pages are recorded

```javascript
const analytics = new FunnelBarnClient({
  apiKey: 'your-project-scoped-api-key',
  endpoint: 'https://funnelbarn.example.com',
  recording: true,
  recordInclude: ['/checkout/**', '/signup'],
  recordExclude: ['/admin/**', '/account/password'],
});
```

`recordInclude` and `recordExclude` are checked first. Server-side rules (set from the dashboard) are applied next. If no rule matches, the page is recorded by default.

A recording masks what a visitor types. Every input, textarea and select shows one asterisk per character, and the text of a `contenteditable` element is masked. A site opts a field out by name with `recordUnmaskInputs: ['coupon']`; there is no switch to unmask every field. Before 1.2.0 only password fields were masked. To hide a whole element and its contents, add the `fb-block` CSS class to it.

### Addresses without the query string

`stripQuery: true`, or `data-strip-query` on the script tag, cuts every address the client sends at the first `?` or `#`: the page `url` and the `referrer` on events (page views, tracked events, engagement, web vitals), `page_url` on a recording chunk, the page location inside the recording, and the URLs stored with linked requests. The `utm_*` fields are read from the full address first, so campaign reporting keeps working. The default is unchanged. What it does not cover: text that the page itself shows (a title, a heading, a link target in the recorded page) and values you pass in `properties`.

### Leaving out device details

The first page view of a page load carries `session_signals`: screen width and height, pixel ratio, touch, CPU core count, dark mode, reduced motion and time zone. `disableSessionSignals: true`, or `data-no-session-signals` on the script tag, sends none of them. Web vitals are still sent. Use it on a site whose privacy statement excludes device details. Available from 1.6.0.

```html
<script src="https://your-funnelbarn-instance/sdk.js?v=1.6.0" data-api-key="fb_xxx" data-no-session-signals defer></script>
```

### Page activity

From 1.7.0 the client also reports what happens on a page. Nothing a visitor types is read.

| What | How it arrives |
|---|---|
| Scroll depth (percent), visible time (ms, at most 30 minutes) and clicks | On the `web_vitals` event of the view, sent when the page is hidden or left, and again if the visitor comes back and does more |
| A link to another host | A `click_out` event with `destination` (host and path, no query string; only `mailto` or `tel` for those links) |
| A form | `form_start` at the first field a visitor enters and `form_submit`, with `form` set to the form's `id`, `name` or action path |

A page view is now sent at once and no longer waits for the next flush.

### Ruling recording out on a page

`disableRecording: true`, or `data-no-recording` on the script tag, stops the client from ever recording on that page. It wins over `recording: true`, `data-recording="true"` and the project's recording setting, and the client does not fetch the recording config. Use it on a site whose privacy statement excludes session recording, so no server setting can switch it on.

```html
<script src="https://your-funnelbarn-instance/sdk.js" data-api-key="fb_xxx" data-no-recording defer></script>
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

## TypeScript

The package ships full TypeScript types. The main types you'll use are:

```typescript
import type { FunnelBarnOptions, EventProperties } from '@funnelbarn/js';
```
