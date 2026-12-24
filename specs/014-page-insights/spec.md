# Spec 014: Page insights

**Spec**: `specs/014-page-insights/`
**Status**: Partial
**Issues**: [#689](https://github.com/webwiebe/funnelbarn/issues/689)
**Principles touched**: II (SQL stays in the slice), III (ingest does not write in the request), V (bounded batches)

## Purpose

A site owner sees what each page is worth: who reaches it, where they came from, what they do on it, where they go next, and which pages lose people.

## Definitions

- **Page**: host and path of a page view. Lower-cased host without `www.`, no query string, no fragment, no trailing slash except for `/`. A hash route (`#/...`) stays part of the path.
- **View**: one `page_view` event. **Visit**: one session seeing a page on one day.
- **Entry**: the first view of a session. **Exit**: the last view of a session.
- **Engaged**: the view sent `page_engaged` (15 seconds, or half the page scrolled).
- **Left without engaging**: the only view of its session, and not engaged.

## Functional Requirements

### Data (slice 1)

- **FR-001**: The writer MUST derive one row per page view from stored events, in the background, in bounded batches, including events stored before the feature existed. Ingest requests and the ingest worker do not change. Bot traffic is not a view.
- **FR-005**: Entry, exit, previous and next page MUST follow the time the events happened, also when they are stored in another order.
- **FR-002**: The writer MUST keep totals per project, environment, day and page, and the page list MUST read only those totals.
- **FR-003**: Derived rows MUST expire with the event retention and MUST be deleted with their project.
- **FR-004**: A visitor is the identified user when the site sends one, otherwise the session's IP address with browser, operating system and device. The address is stored on the session, with or without a geo database, and read from there, so erasing it there applies here. Addresses are personal data and fall under the GDPR: access and erasure requests apply to them.

### Page list (slice 1)

- **FR-010**: Every page that received a view in the range MUST be listed with views, visits, entries, exit rate and engagement rate.
- **FR-011**: The list MUST sort on every column, search on the path, filter on device, and page at 50 rows with 25, 50, 100 and 250 to choose from.
- **FR-012**: `GET /api/v1/projects/{id}/pages` returns one screen of the list with the totals of every matching page, to a session or a key with `analytics:read`. The range counts in whole UTC days. A rate with nothing to divide by is null and sorts last.
- **FR-013**: The screen at `/pages/:projectId` keeps search, device, period, sort, page size and position in the URL. A change of filter or sort goes back to the first screen.

### Page detail (slice 2)

- **FR-020**: A page MUST have its own address, with filters in the URL so a view can be shared.
- **FR-021**: It MUST show views over time, the totals of the list, load speed, sources and campaigns, previous and next pages, device, browser, operating system, country, datacenter or residential, and light or dark.
- **FR-022**: Every breakdown row MUST act as a filter for the whole screen.
- **FR-023**: Every table MUST sort per column and page. The breakdown cards sit side by side, so they show 10 rows with 10, 25, 50 and 100 to choose from, and hold at most the 500 largest values.
- **FR-024**: `GET /api/v1/projects/{id}/pages/detail?page=` returns it, to a session or a key with `analytics:read`. Each breakdown (`source`, `campaign`, `medium`, `prev`, `next`, `device`, `browser`, `os`, `country`, `connection`, `scheme`) is also a filter parameter, with `(none)` for the views that have no value. Load times are the value three in four views stayed under.
- **FR-025**: The screen is `/pages/:projectId/view?page=`, opened from the list, which passes on its period and device.

### Overview (slice 3)

- **FR-030**: Above the list: views and visits per day, the busiest pages, the pages where most visitors who landed left at once, and the pages that least often engaged. The last two count a page only from 10 entries or 10 views. They follow the list's period, device and search.
- **FR-031**: `GET /api/v1/projects/{id}/pages/overview` returns it from the daily totals, to a session or a key with `analytics:read`.

### Recordings (slice 4)

- **FR-040**: The page screen MUST list the recordings of sessions that saw the page, newest first, under the same filters.
- **FR-041**: A filter that matches no sessions MUST show no recordings.
- **FR-042**: `GET /api/v1/projects/{id}/pages/recordings?page=` lists playable recordings of people, under the parameters of FR-024, 10 per screen with 10, 25, 50 and 100 to choose from. It takes a session and no token, like the recording list. A recording covers a whole session and starts where the session started.

### Visitors (slice 5)

- **FR-045**: A visitor list, for the whole project (`/pages/:projectId/visitors`) and on the page screen under its filters, MUST show who came and how many of them came more than once, sortable per column, paged, with a choice to keep only repeat visitors.
- **FR-046**: A visitor MUST have a screen with their address and every visit with its events in order, newest visit first, with the recordings of each visit, 10 visits per screen with 10, 25, 50 and 100 to choose from. A screen lists at most 2000 events and says so when there are more.
- **FR-047**: `GET /api/v1/projects/{id}/pages/visitors` and `GET /api/v1/projects/{id}/pages/visitor?session=` take a session and no token. A visitor is named by one of their sessions, so no address appears in a URL.

### More signals (slice 6, SDK)

- **FR-050**: From JS SDK 1.7.0 the browser reports how far a view was scrolled, how long it was visible and how often it was clicked on the view's `web_vitals` event, a `click_out` event for a link to another host, and `form_start` and `form_submit` for forms. Each of the three groups can be switched off, and none holds typed text. A page view is sent at once.
- **FR-053**: The writer MUST keep the furthest a view got over every report of it, and one row per click-out or form event of a view. The page screen MUST show the middle time on screen, clicks per view, the share of views that reached each quarter of the page, the destinations clicked and the forms started and sent, under the screen's filters, in tables that sort and page. The visit timeline shows the same in words.
- **FR-052**: A site MAY switch on a lasting visitor id in the browser, which recognises a returning visitor across address changes.
- **FR-051**: Route changes of single-page sites count as views when the site opts in, so sites that call `page()` themselves do not count twice.

## Open Questions

- Paths that carry ids (`/order/123`) list as separate pages. Grouping rules come after the first slices show how often this happens.

## Tests

- FR-001 to FR-005: `internal/features/pages/indexer_test.go`; page keys in `key_test.go`; every per-event lookup uses an index (`plan_test.go`); events stored out of order (`order_test.go`); a step waits for another writer and a failed step is read again (`lock_test.go`, `retry_test.go`); project merges carry the derived rows (`internal/repository/project_merge_test.go`).
- FR-010 to FR-013: `internal/features/pages/list_test.go`, the `pages_*` golden cases in `internal/api`, `web/src/pages/Pages.test.tsx`, `web/src/lib/api.pages.test.ts`.
- FR-020 to FR-025: `internal/features/pages/detail_test.go`, the `pages_a_detail*` golden cases, `web/src/pages/PageDetail.test.tsx`.
- FR-030, FR-031: `internal/features/pages/overview_test.go`, the `pages_a_overview` golden case, `web/src/pages/Pages.test.tsx`.
- FR-040 to FR-042: `internal/features/pages/recordings_test.go`, the `pages_a_recordings` golden case, `web/src/pages/PageDetail.test.tsx`.
- FR-045 to FR-047: `internal/features/pages/visitors_test.go`, the `pages_a_visitor*` golden cases, `web/src/pages/Visitors.test.tsx`, `web/src/lib/api.pages.test.ts`.
- The list, a page and its visitors on a deployed environment: `e2e/pages.spec.ts`. The stored address without a geo database: `internal/ingest/pipeline/persist_test.go`.
- FR-050, FR-053: `sdks/js/test/activity.test.mjs`, `internal/features/pages/detail_test.go`, `web/src/pages/PageDetail.test.tsx`, `web/src/components/pages/visitorText.test.ts`.

## Drift

| Gap | Effect |
|---|---|
| Route changes (FR-051) and a lasting visitor id (FR-052) are not built. | A single-page site counts a route change only when it calls `page()`; a visitor whose address changes counts as new. |
| Scroll depth, time on screen and click-outs are not in the daily totals. | The page list cannot be sorted on them. |
| An activity report stored before its page view is dropped. | A view left within the time it takes to send the view can show no activity. |
| The page screen reads the rows of one page on request, through the page index. | A page with very many views in the range takes longer to open than the list. |
| The page list shows returning visits per page and no visitor count; the page screen has the count. | Pages cannot be sorted on visitors. |
| A visitor list reads every matching view on request. | It slows with the number of views in the period. |
