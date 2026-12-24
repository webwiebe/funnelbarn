# Feature Specification: FunnelBarn, Analytics & Funnel Tracking

**Spec**: `specs/001-analytics-funnel/`
**Status**: Partial
**Last verified against the tree**: 2026-10-17 at `ea1b0e6`
**Issues**: #627, [#226](https://github.com/webwiebe/funnelbarn/issues/226), [#326](https://github.com/webwiebe/funnelbarn/issues/326)
**Principles touched**: II, III, IV, V
**Created**: 2026-04-28

---

## Problem Statement

### The Cost of Commercial Analytics

Product teams that want to understand their users face an uncomfortable choice:

1. **Financial cost at scale**: Mixpanel and Amplitude price per event volume. A high-traffic SaaS product can spend $500 to $5,000 per month on analytics alone.

2. **Privacy and compliance burden**: Sending user behavior data to US-hosted third-party servers conflicts with GDPR, the Swiss DPA, and a growing number of national privacy regulations.

3. **Vendor lock-in**: Analytics data trapped in a vendor's data model cannot be migrated cleanly.

4. **Trust erosion**: Privacy-conscious users object to third-party tracking scripts. Ad blockers block analytics, which causes systematic data loss.

Self-hosted alternatives exist (Umami, Matomo, PostHog) but carry heavy infrastructure requirements, a large maintenance burden, or feature sets too small for conversion funnel work.

---

## Solution

**FunnelBarn** is a self-hosted analytics and funnel tracking server. The operator deploys one Go binary (or one container), points a domain at it, and owns all analytics data on their own infrastructure. Production and staging split the process into a writer, readers and a Valkey queue (spec 012); testing and the Debian package run one process.

### Design Principles

1. **Privacy-first**: No cross-site tracking. No cookies for session tracking. No third-party script dependencies. Session identifiers derive from a one-way hash.
2. **Simple operations**: Go binary, SQLite database, no PostgreSQL.
3. **High-throughput ingest**: A durable local spool decouples ingest latency from database writes. The HTTP handler returns after enqueueing; a background worker enriches and persists.
4. **Developer-friendly distribution**: Docker images, a Debian package, a Homebrew formula and SDKs for JavaScript, Go and Python.
5. **Self-reporting**: FunnelBarn reports its own errors to BugBarn when configured.

---

## Target Users

- **The Indie Hacker** runs a SaaS product solo and wants product analytics without a large bill.
- **The Privacy Officer** at a European SaaS company needs an auditable record of what data is collected and where it lives.
- **The SaaS Founder** wants funnel analysis and UTM attribution without enterprise pricing.
- **The Backend Developer** instruments server-side events from a multi-service platform.
- **The Marketer** needs to know which UTM sources convert.

---

## User Stories

Each story lists the requirements that implement it. Stories whose behaviour the tree lacks appear under Drift.

1. **Self-host in minutes** (FR-001, FR-002, FR-018). A container started with an API key accepts a pageview at `POST /api/v1/events` with `202 Accepted`, and `GET /api/v1/health` answers without authentication.
2. **See which pages drive conversions** (FR-009, FR-010). The dashboard shows event and session counts, bounce rate, top pages, top referrers, top browsers, UTM breakdowns and a time series over a selectable range.
3. **Analytics without direct identifiers** (FR-004, FR-005, FR-006). Session identifiers derive from a one-way hash; client user IDs are hashed before storage.
4. **Instrument a site with one script tag** (FR-016). The JavaScript SDK batches events and flushes every 5 seconds or on `beforeunload`.
5. **Define multi-step funnels** (FR-011, FR-012, FR-013, FR-065). Funnels have ordered steps, optional property filters and a conversion window; analysis returns per-step counts.
6. **Install through Docker, Debian or Homebrew** (FR-018).
7. **Instrument a Go or Python backend** (FR-016).
8. **Set a data retention policy** (FR-015, see spec 005).

---

## Functional Requirements

### Ingest and processing

- **FR-001**: The system MUST accept events at `POST /api/v1/events`, authenticated by an API key, and answer `202 Accepted` after the event is enqueued. Issues: none. Tests: `internal/ingest/handler_test.go::TestServeHTTP_Accepted`, `internal/ingest/handler_test.go::TestServeHTTP_Unauthorized`, `internal/ingest/handler_test.go::TestServeHTTP_BodyTooLarge`.
- **FR-002**: The ingest handler MUST NOT write to the database in the request path; it appends to the on-disk spool (or the Valkey ingest queue in reader mode). Issues: none. Tests: `internal/spool/spool_test.go::TestAppend_ReadRecords`, `cmd/funnelbarn/mode_test.go::TestReaderPublishesAndTheWriterApplies`.
- **FR-003**: A background worker MUST read spool records from a persisted cursor and write them to SQLite, and a malformed record MUST advance the cursor. Issues: none. Tests: `internal/spool/spool_test.go::TestCursor_RoundTrip`, `internal/ingest/pipeline/spool_test.go::TestSkipMalformedAdvancesCursor`.
- **FR-004**: An event without a valid client session ID MUST receive a session ID that is the first 32 hex characters of SHA-256 over the client IP truncated to /24 (IPv4) or /48 (IPv6), the user agent, the project slug, the environment and a 30-minute time window. Issues: [#226](https://github.com/webwiebe/funnelbarn/issues/226). Tests: `internal/session/fingerprint_test.go::TestFingerprint_IPv4AnonymizationSlash24`, `internal/session/fingerprint_test.go::TestFingerprint_IPv6AnonymizationSlash48`, `internal/session/fingerprint_test.go::TestFingerprint_RotatesAcrossWindows`, `internal/ingest/pipeline/process_test.go::TestProcessRecord_SessionFingerprintFallback`.
- **FR-005**: A client-supplied user ID MUST be SHA-256 hashed before storage. Issues: none. Tests: `internal/enrich/enrich_test.go::TestHashUserID`, `internal/ingest/pipeline/process_test.go::TestProcessRecord_UserIDHashed`.
- **FR-006**: The worker MUST extract UTM parameters from the event URL, and UTM values in the payload MUST override those from the URL. Issues: none. Tests: `internal/ingest/pipeline/process_test.go::TestProcessRecord_UTMFromURL`, `internal/ingest/pipeline/process_test.go::TestProcessRecord_UTMPayloadOverridesURL`, `internal/enrich/enrich_test.go::TestExtractUTM`.
- **FR-007**: The worker MUST parse the user agent into browser, operating system and device type. Issues: none. Tests: `internal/enrich/enrich_test.go::TestParseUA_Browsers`, `internal/enrich/enrich_test.go::TestParseUA_OS`, `internal/enrich/enrich_test.go::TestParseUA_DeviceTypes`.
- **FR-008**: The worker MUST reduce a referrer URL to its domain. Issues: none. Tests: `internal/enrich/enrich_test.go::TestExtractReferrerDomain`.
- **FR-014**: The ingest handler MUST answer `429` when its in-memory queue (32768 records) is full. Issues: none. [inferred]
- **FR-015**: Events older than the retention window (default 90 days, `FUNNELBARN_EVENT_RETENTION_DAYS`) MUST be deleted by the maintenance pass. Issues: none. Tests: `internal/repository/store_events_test.go::TestStore_PurgeOldEvents` (details in spec 005).
- **FR-019**: A replayed event with an already stored ingest ID MUST NOT be stored twice. Issues: none. Tests: `internal/ingest/pipeline/apply_test.go::TestIngestApply_StoresOnceOnRedelivery`.
- **FR-061**: A failed spool rotation MUST leave the spool writable: after a failed close, rename or reopen the active segment is reopened, or the next write opens it. Writes after `Close` return `spool.ErrClosed`. Issues: [#426](https://github.com/webwiebe/funnelbarn/issues/426). Tests: `internal/spool/rotate_failure_test.go::TestRotate_FailedRenameKeepsSpoolWritable`, `internal/spool/rotate_failure_test.go::TestRotate_FailedReopenRecoversOnNextAppend`, `internal/spool/rotate_failure_test.go::TestRotate_FailedRenameAndReopen`, `internal/spool/close_test.go::TestAppend_AfterCloseFails`.

### Dashboard and funnels

- **FR-009**: The dashboard endpoint `GET /api/v1/projects/{id}/dashboard` MUST return event count, session count, top pages, top referrers, a time series and bounce rate for the requested range. Issues: none. Tests: `internal/api/handlers_test.go::TestHandleDashboard_Success`, `internal/api/handlers_test.go::TestHandleDashboard_TimeRanges`, `internal/repository/store_events_test.go::TestStore_BounceRate`, `internal/repository/store_events_test.go::TestStore_TopPages`.
- **FR-010**: The dashboard MUST report top browsers and top UTM sources, mediums and campaigns. Issues: none. Tests: `internal/repository/store_events_test.go::TestStore_TopBrowsers`, `internal/repository/events_test.go::TestTopUTMSources`, `internal/repository/store_events_test.go::TestStore_TopUTMMediums`, `internal/repository/store_events_test.go::TestStore_TopUTMCampaigns`.
- **FR-011**: The system MUST offer funnel create, list, update and delete under `/api/v1/projects/{id}/funnels`, with ordered steps that each match an event name. Issues: none. Tests: `internal/api/funnels_test.go::TestHandleUpdateFunnel_NoSteps_Returns422`, `internal/api/funnels_test.go::TestHandleUpdateFunnel_EmptyStepEventName_Returns422`, `internal/repository/store_funnels_test.go::TestStore_CreateFunnel_WithSteps`.
- **FR-012**: `GET /api/v1/projects/{id}/funnels/{fid}/analysis` MUST return per-step counts for the requested date range, with steps completed in order within the funnel's conversion window. Issues: none. Tests: `internal/repository/funnels_user_scope_test.go::TestAnalyzeFunnel_UserScopeOrderedWithinWindow`, `internal/repository/events_test.go::TestAnalyzeFunnel_EmptyReturnsNoError`.
- **FR-013**: A funnel step MUST be able to filter on event properties, and segment queries MUST be scoped to the project. Issues: none. Tests: `internal/repository/events_test.go::TestAnalyzeFunnel_WithEqSegment`, `internal/repository/events_test.go::TestAnalyzeFunnel_SegmentJoinIsProjectScoped`.

### Auth, distribution and operations

- **FR-020**: Admin login with username and password MUST set a signed session cookie, reject a wrong password, and protect state-changing requests with a CSRF token keyed by the session secret. Issues: none. Tests: `internal/api/api_test.go::TestHandleLogin_Success`, `internal/api/api_test.go::TestHandleLogin_WrongPassword`, `internal/auth/auth_test.go::TestCSRFToken_KeyedBySessionSecret`.
- **FR-021**: API keys MUST be created with a scope from `full`, `ingest`, `analytics:read`, `flags:read` and `flags:write`, and an invalid scope MUST be refused. Issues: none. Tests: `internal/api/api_test.go::TestHandleCreateAndDeleteAPIKey`, `internal/api/api_test.go::TestHandleCreateAPIKey_InvalidScope`, `internal/api/analytics_tokens_test.go::TestCreateAPIKey_AcceptsAnalyticsReadScope`.
- **FR-022**: `GET /api/v1/health` MUST answer without authentication and report a database failure. Issues: none. Tests: `internal/api/api_test.go::TestHandleHealth`, `internal/api/api_test.go::TestHandleHealth_DBDown`.
- **FR-016**: The repository MUST ship SDKs for JavaScript (`sdks/js`), Go (`sdks/go`) and Python (`sdks/python`); the JavaScript SDK MUST flush its batch every 5 seconds by default. Issues: [#326](https://github.com/webwiebe/funnelbarn/issues/326). [inferred]
- **FR-017**: The binary MUST offer the subcommands `version`, `worker-once`, `replay-dead-letter`, `user`, `project`, `apikey` and `flag`. Issues: none. [inferred]
- **FR-018**: Distribution MUST cover container images (`deploy/docker`), a Debian package with a post-install script (`deploy/deb`), a Homebrew formula and per-environment Kubernetes manifests (`deploy/k8s/{testing,staging,production}`). Issues: none. [inferred]
- **FR-023**: The server MUST report its own errors to BugBarn when a self-reporting endpoint and key are configured. A crash is reported as a FATAL event with the panic value and stack, and every report carries `FUNNELBARN_ENVIRONMENT` (production when unset) as its environment. Issues: #545. [inferred]
- **FR-024**: A new project whose slug ends in an environment name (`-prod`, `-production`, `-staging`, `-test`, `-e2e`, `-dev` and the other aliases of `internal/environment`) MUST be refused with a validation error on the API create, the CLI and the setup endpoint; an existing project of that name keeps working. The environment is an attribute of the event, never a separate project. Issues: [#545](https://github.com/webwiebe/funnelbarn/issues/545). Tests: `internal/service/projects_test.go::TestProjectService_RefusesEnvironmentSuffix`, `internal/service/projects_test.go::TestProjectService_EnsureProjectPendingKeepsExistingEnvSuffixedProject`.
- **FR-025**: `funnelbarn flag create --project --key [--on-in]` MUST create a boolean on/off flag with default variant off, optionally on for everyone in one environment, and MUST leave an existing key untouched so a repeat run changes nothing. Issues: #539. Tests: `cmd/funnelbarn/cli_flag_test.go::TestRunFlagCmd_CreatesOffFlagWithEnvironmentRuleOnce`.
- **FR-062**: `funnelbarn flag set --project --key --split=<variant>=<percent>,...` and the MCP `update_flag` field `split` MUST set a percentage rollout over the flag's variants. The percentages MUST add up to 100 and every name MUST be a variant of the flag; the CLI adds the boolean variants `on`, `true`, `off` and `false` when the split names them, and makes the flag an active experiment, because a config flag serves its default to everyone. A repeat run changes nothing. Tests: `cmd/funnelbarn/cli_flag_test.go::TestRunFlagSet_SplitAddsBooleanVariantsAndRejectsBadSplits`, `internal/mcp/tools_flags_test.go::TestUpdateFlagTool_SetsSplitWithNewVariants`, `internal/service/flag_split_test.go`.
- **FR-063**: `GET /api/v1/key-check` MUST answer 204 when the `x-funnelbarn-api-key` header (the one `POST /api/v1/events` reads) is a key it accepts and 401 when it is missing, unknown or revoked. It MUST store nothing and share the events rate limit, so a post-deploy check can fail when FunnelBarn rejects a site key. Tests: golden cases `key_check` and `key_check_unknown_key` in `internal/api/golden_cases_test.go`.
- **FR-064**: The reads `GET /api/v1/projects/{id}/funnels/{fid}/segments`, `.../abtests/{abid}/analysis`, `.../widgets/{wid}/breakdown` and `.../widgets/breakdowns` MUST take the `environment` query parameter like the other project reads: empty keeps every environment, a canonical name or alias filters, and an unknown value answers 400 naming the valid values. The Insights page sends the viewer's selected environment on its widget and distribution reads. Issues: [#545](https://github.com/webwiebe/funnelbarn/issues/545). Tests: `internal/api/feature_reads_environment_test.go::TestFeatureReadsRejectUnknownEnvironment`, `internal/repository/events_test.go::TestFunnelSegmentData_FiltersByEnvironment`, `internal/features/abtests/store_test.go::TestStore_AnalyzeABTest_FiltersByEnvironment`, `internal/features/widgets/store_test.go::TestWidgetBreakdown_FiltersByEnvironment`, `web/src/lib/api.test.ts`.
- **FR-065**: A property filter on a funnel step, an A/B test or the event counts compares its string value with the stored JSON value: a true bool matches `true` and `1`, a false bool `false` and `0`, anything else its text form, and a missing property never matches. A segment rule on `dark_mode` MUST accept the same four words for its boolean. Issues: [#627](https://github.com/webwiebe/funnelbarn/issues/627). Tests: `internal/repository/funnels_bool_filter_test.go::TestAnalyzeFunnelStepFilterOnBoolAndNumberProperties`, `internal/repository/funnels_bool_filter_test.go::TestSegmentRuleOnDarkModeAcceptsBoolWords`, `internal/features/abtests/store_test.go::TestStore_AnalyzeABTest_FiltersOnBoolProperty`.
- **FR-026**: An API key MAY be mapped to an environment (`funnelbarn apikey set-environment`). An event ingested with such a key MUST be filed under that environment whatever its payload says, and a key without a mapping MUST leave the payload's environment alone. A failed key lookup MUST NOT refuse the event. Issues: #545. Tests: `internal/ingest/pipeline/process_test.go::TestProcessRecord_KeyEnvironmentOverridesPayload`, `internal/ingest/handler_test.go::TestServeHTTP_RecordCarriesTheKeyEnvironment`, `internal/repository/store_events_test.go::TestStore_APIKeyEnvironment`.
- **FR-027**: `funnelbarn project merge --from --to [--env] [--dry-run]` MUST move every row of every table with a `project_id` from the source project to the target in one transaction, move the source's API keys (setting their environment to `--env` when given), repoint cross-project funnels, and mark the source `archived`. A row whose key the target already holds (flag key, session id, event name mapping, per-project settings) MUST stay with the source, and nothing is deleted. `--dry-run` MUST report the exact counts and change nothing. Issues: [#545](https://github.com/webwiebe/funnelbarn/issues/545). Tests: `internal/repository/project_merge_test.go::TestMergeProjects_MovesEveryTableAndKeepsEveryColumn`, `internal/repository/project_merge_test.go::TestMergeProjects_ListsEveryTableWithAProjectID`, `cmd/funnelbarn/cli_project_merge_test.go::TestRunProjectMerge`.
- **FR-028**: The dashboard MUST filter every view on the `production` environment until the viewer picks another, and "All envs" MUST be a remembered choice (`web/src/lib/selectedEnvironment.ts`). The API keeps an empty `environment` parameter meaning every environment, so existing API clients and MCP tools read what they read today. Issues: [#545](https://github.com/webwiebe/funnelbarn/issues/545). Tests: `web/src/lib/selectedEnvironment.test.ts`.
- **FR-029**: An archived project (`status = 'archived'`, set by `project merge`) MUST leave the project lists of the dashboard, the API and the MCP tools, and MUST still resolve by slug. Issues: [#545](https://github.com/webwiebe/funnelbarn/issues/545). Tests: `internal/repository/project_merge_test.go::TestListProjects_HidesArchivedProjects`.
- **FR-030**: `/api/v1/client-config` MUST carry `brandtrace_site_key` when `FUNNELBARN_BRANDTRACE_SITE_KEY` is set and MUST leave it out when it is empty; the dashboard loads the BrandTrace SDK with that key and stays off without it. The key is public (allow-listed per origin by BrandTrace). Issues: [#539](https://github.com/webwiebe/funnelbarn/issues/539). Tests: `internal/api/client_config_test.go::TestClientConfig_ServesTheBrandTraceSiteKeyOnlyWhenSet`, `web/src/lib/brandtrace.test.ts`.
- **FR-031**: `funnelbarn apikey revoke --id <key id>` MUST delete one API key, MUST refuse a key that is the only one its project holds, and MUST print the key name, scope and last use but never the key or its hash (iambarn#515). Issues: iambarn#515. Tests: `cmd/funnelbarn/cli_apikey_revoke_test.go`.
- **FR-032**: The `202` body of `POST /api/v1/events` and `POST /api/v1/recordings/chunk` MUST carry `project`, the slug the request was filed under, when it is known, and `warning` when a project-scoped key arrives with an `x-funnelbarn-project` header that names another project (slug or id). The key's project still wins and the status stays `202`; both fields are additive. The first mismatch per project and header value is logged at Warn, never Error. Issues: #564. Tests: `internal/ingest/project_header_test.go`, `internal/api/recordings_project_header_test.go`.
- **FR-033**: A queued or spooled event record whose body cannot become an event (invalid base64 or JSON, or no event name) MUST be treated as a permanent failure: it is parked in the dead-letter file with reason `invalid_payload` at once, without retries, and logged at Warn, never Error. `POST /api/v1/events` keeps answering `202` for such a body. Issues: #554. Tests: `internal/ingest/pipeline/apply_test.go`, `internal/ingest/pipeline/process_test.go`.
- **FR-066**: A browser (`Accept` contains `text/html`) that meets a failure on the sign-in callback or at the start of sign-in MUST end on the dashboard sign-in page (`/login?error=<code>`), never on JSON. The code is one of `expired`, `failed`, `unavailable` or `access_denied`; the page maps each to a fixed message with a "Sign in again" button, and any other code gets the general message. Text from the URL or the provider is never shown. A stale or mismatched state or nonce restarts sign-in once and keeps the wanted page (`return_to`, a same-site path kept in `funnelbarn_oidc_return`; the `funnelbarn_oidc_retry` cookie, 2 minutes, stops a second restart); with a live session the browser goes to the wanted page without an error. Requests that do not accept `text/html` keep their JSON answers, state, nonce and PKCE checks stay as strict, and the reason of each failure is logged. Tests: `internal/api/oidc_signin_errors_test.go`, `web/src/pages/Login.test.tsx`, `web/src/lib/signInErrors.test.ts`.
- **FR-067**: The repository MUST ship OpenFeature providers on top of `POST /api/v1/evaluate`: `sdks/go/openfeature` (its own module, tagged `sdks/go/openfeature/vX.Y.Z`) for the OpenFeature Go SDK with boolean, string, float, integer and object values, and `@funnelbarn/js/openfeature` (a separate entry point, so `/sdk.js` does not grow) for the OpenFeature web SDK. A timeout (default two seconds), an outage, an unknown flag or a value of the wrong type MUST give the caller's default plus an OpenFeature error code (`FLAG_NOT_FOUND`, `TYPE_MISMATCH`, `GENERAL`); the targeting key MUST travel in the evaluation context. The browser provider MUST work with the public ingest key alone, MUST keep nothing in localStorage, sessionStorage or cookies, and MUST look a flag up once per context. Issues: [#675](https://github.com/webwiebe/funnelbarn/issues/675). Tests: `sdks/go/openfeature/provider_test.go`, `sdks/js/test/openfeature.test.mjs`.
- **FR-068**: Ingest MUST store `redacted` in place of the value of a sensitive parameter in the page address, the referrer, URL-shaped properties, trace addresses and recording events: the names `t`, `token`, `code`, `user_code`, `state`, `invite`, `key`, `api_key`, `apikey`, `auth`, `jwt`, `otp`, `sig` and `signature` as whole names, and any name containing `token`, `secret` or `password`, ignoring case. utm values are unaffected. Rows stored before a name was added are not rewritten by that change. Issues: [#676](https://github.com/webwiebe/funnelbarn/issues/676). Tests: `internal/enrich/redact_params_test.go`, `internal/ingest/pipeline/process_test.go::TestProcessRecord_RedactsMailLinkToken`.
- **FR-069**: With the JavaScript SDK option `disableSessionSignals` (script tag `data-no-session-signals`) the client MUST send no `session_signals` (screen width and height, pixel ratio, touch, CPU core count, dark mode, reduced motion, time zone) on any page view; web vitals are still sent. The default sends them on the first page view of a load. Tests: `sdks/js/test/sdk.test.mjs` (`disableSessionSignals`).

---

## Non-Functional Requirements

| ID | Category | Requirement |
|----|----------|-------------|
| NFR-001 | Durability | No accepted event (202) is lost on a crash; the spool and cursor persist it |
| NFR-002 | Security | API keys are stored as hashes; the plaintext is shown once at creation |
| NFR-003 | Ops | Configuration through environment variables (`FUNNELBARN_*`) |
| NFR-004 | Ops | Structured JSON logging through `slog` |

The performance, memory and availability targets of the first draft (ingest p99 under 5 ms, 256 MB RAM, dashboard under 500 ms at 10M events) have no test or gate in the tree and are not claims of this spec.

---

## Non-Goals

- A paid hosted cloud version.
- Ad network conversion API integrations.
- Native mobile SDKs (iOS, Android).
- Horizontal write scaling: SQLite has one writer.

## Drift

| Claim | Source | Tree |
|---|---|---|
| No IP address is stored in any table | Design Principles, Story 3, NFR-006 | `sessions` has an `ip` column (`internal/repository/migrations/00010_session_geo.sql`, kept by `00034_sessions_composite_key.sql`) with geo fields, and `internal/api/anonymize.go` erases them on request; the anonymized /24 prefix feeds only the session hash |
| Session ID is a hash of IP prefix and user agent | Story 3 | The hash also includes project slug, environment and a 30-minute window (`internal/session/fingerprint.go`) |
| `DELETE /api/v1/projects/{id}/sessions/{hash}` erases a session's events | Story 3, FR-035 | No such route in `internal/api/server.go`; `anonymize.go` clears geo and IP fields of sessions instead |
| `site/` is the Astro marketing and docs site, deployed to GitHub Pages | specs/001 tasks T-234 and T-900, plan | Retired 2026-11-26 (chief decision, #539): funnelbarn.webwiebe.nl is served by rapid-root's `funnelbarn-site`. The product docs live in `docs/product/`; `internal/stats/ztest_docs_test.go` reads `docs/product/ab-tests.md` |
| Weekly email digest, SMTP delivery and threshold alert rules | Stories 6 and 15, FR-036 to FR-039 | No SMTP, digest or alert-rule code under `internal/` or `cmd/` |
| CSV export `GET /api/v1/projects/{id}/export` | Story 14, FR-034 | No such route and no `text/csv` response in the tree |
| UTM attribution report with first-touch and last-touch models and campaign comparison | Story 7, FR-031 | The dashboard lists top UTM sources, mediums and campaigns; no attribution model or comparison endpoint |
| Cohort and retention curves, real-time SSE stream | FR-051, FR-052, FR-054 | Not present; the only `text/event-stream` use is the MCP test |
| Rate limit per API key | FR-058 | Limiters are per client IP and route group (`FUNNELBARN_LOGIN_RATE_*`, `FUNNELBARN_API_RATE_*`; spec 013) |
| Django middleware helper | Story 11, FR-060 | No Django code in `sdks/python` |
| Session tokens are HMAC-signed | NFR-010 | HMAC is used for the CSRF token and webhook signatures (`internal/auth/auth.go`, `internal/ghwebhook`); session cookie signing not established |
| `FUNNELBARN_RETENTION_DAYS` configures retention | Story 13 | The variable is `FUNNELBARN_EVENT_RETENTION_DAYS`, default 90 (`internal/config/config.go`) |
| Geo-IP lookup is a future item | FR-050 | `internal/geoip` exists and enriches sessions |
| Multi-user roles and OpenAPI | FR-056, FR-057 | OIDC login exists (`internal/api/oidc.go`); OpenAPI contract tests exist (`internal/api/contracts_test.go`); role model not established |
| Promised "single binary, no Redis" | Design Principles | Production and staging use a Valkey queue between readers and the writer (spec 012) |
| Litestream replication gives under 1 s data loss | NFR-008 | `deploy/docker/litestream.yml` exists; the replication window is not established |
| Features outside this spec | n/a | The tree also holds feature flags, A/B tests, session recording, an MCP server, agents, canonical overview funnels and branded ingest hosts, which no spec in this folder covers except 011 (recording) |

## Proof contract

- [ ] A pageview posted to a running server returns `202` and appears in the dashboard counts after the worker runs.
- [ ] Two events from the same IP prefix, user agent, project and environment inside one 30-minute window share a session ID (`internal/session/fingerprint_test.go::TestFingerprint_StableWithinWindow`).
- [ ] A user ID sent by a client never appears in plaintext in the `events` table (`internal/ingest/pipeline/process_test.go::TestProcessRecord_UserIDHashed`).
- [ ] A funnel with three steps returns non-increasing step counts for a seeded dataset.
- [ ] `GET /api/v1/health` answers `200` without credentials (`internal/api/api_test.go::TestHandleHealth`).

## Sources

- `internal/ingest/handler.go`, `internal/ingest/pipeline/process.go`, `internal/session/fingerprint.go`, `internal/enrich/enrich.go`
- `internal/api/server.go`, `internal/api/funnels.go`, `internal/api/dashboard.go`, `internal/api/anonymize.go`
- `internal/repository/migrations/00010_session_geo.sql`, `internal/config/config.go`
- `sdks/js/src/index.ts`, `deploy/`
