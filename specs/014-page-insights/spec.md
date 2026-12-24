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
- **FR-002**: The writer MUST keep totals per project, environment, day and page, and the page list MUST read only those totals.
- **FR-003**: Derived rows MUST expire with the event retention and MUST be deleted with their project.
- **FR-004**: A visitor is the identified user when the site sends one, otherwise the session's IP address with browser, operating system and device. The address is read from the session, so erasing it there applies here. Addresses are personal data and fall under the GDPR: access and erasure requests apply to them.

### Page list (slice 1)

- **FR-010**: Every page that received a view in the range MUST be listed with views, visits, entries, exit rate and engagement rate.
- **FR-011**: The list MUST sort on every column, search on the path, filter on device, and page at 50 rows with 25, 50, 100 and 250 to choose from.
- **FR-012**: `GET /api/v1/projects/{id}/pages` returns one screen of the list with the totals of every matching page, to a session or a key with `analytics:read`. The range counts in whole UTC days. A rate with nothing to divide by is null and sorts last.
- **FR-013**: The screen at `/pages/:projectId` keeps search, device, period, sort, page size and position in the URL. A change of filter or sort goes back to the first screen.

### Page detail (slice 2)

- **FR-020**: A page MUST have its own address, with filters in the URL so a view can be shared.
- **FR-021**: It MUST show views over time, the totals of the list, load speed, sources and campaigns, previous and next pages, device, browser, operating system, country, datacenter or residential, and light or dark.
- **FR-022**: Every breakdown row MUST act as a filter for the whole screen.
- **FR-023**: Every table MUST sort per column and page as in FR-011.

### Overview (slice 3)

- **FR-030**: Graphs of the busiest pages, and lists of pages with low engagement and high exit rate, counting only pages with enough views to mean something.

### Recordings (slice 4)

- **FR-040**: The page screen MUST list the recordings of sessions that saw the page, newest first, under the same filters.
- **FR-041**: A filter that matches no sessions MUST show no recordings.

### Visitors (slice 5)

- **FR-045**: The list and the page screen MUST show visitors and how many of them are returning.
- **FR-046**: A visitor MUST have a screen with their address and every visit and interaction in order, reachable from the page screen.

### More signals (slice 6, SDK)

- **FR-050**: The browser SDK records how far the page was scrolled, how long it was visible, interaction count, click-out destinations and form use, each switchable off, none holding typed text.
- **FR-052**: A site MAY switch on a lasting visitor id in the browser, which recognises a returning visitor across address changes.
- **FR-051**: Route changes of single-page sites count as views when the site opts in, so sites that call `page()` themselves do not count twice.

## Open Questions

- Paths that carry ids (`/order/123`) list as separate pages. Grouping rules come after the first slices show how often this happens.

## Tests

- FR-001 to FR-004: `internal/features/pages/indexer_test.go`; page keys in `key_test.go`; every per-event lookup uses an index (`plan_test.go`); project merges carry the derived rows (`internal/repository/project_merge_test.go`).
- FR-010 to FR-013: `internal/features/pages/list_test.go`, the `pages_*` golden cases in `internal/api`, `web/src/pages/Pages.test.tsx`, `web/src/lib/api.pages.test.ts`.

## Drift

| Gap | Effect |
|---|---|
| Only the data and the page list (FR-001 to FR-013) exist. | The screens of FR-020 onwards are not built yet (#689). |
| The list shows returning visits and no visitor count. | FR-045 is not met. |
| The indexer takes events in the order they were stored. | An event stored late, for instance from a replayed spool, can leave the wrong view of a session marked as entry or exit. |
