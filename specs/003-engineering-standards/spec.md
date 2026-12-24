# Engineering Standards: Architecture Patterns & Code Quality

**Spec**: `specs/003-engineering-standards/`
**Status**: Partial
**Last verified against the tree**: 2026-10-17 at `ea1b0e6`
**Issues**: [#196](https://github.com/webwiebe/funnelbarn/issues/196), [#273](https://github.com/webwiebe/funnelbarn/issues/273), [#275](https://github.com/webwiebe/funnelbarn/issues/275)
**Principles touched**: I, VII, VIII, IX
**Created**: 2026-04-30

---

## Purpose

CI enforces the architecture and quality rules of the codebase mechanically. The enforced rules are listed under Functional Requirements; the targets the tree does not meet are listed under Drift. The constitution at `.specify/memory/constitution.md` holds the principles that have a gate or test behind them.

## Functional Requirements

### Backend architecture

- **FR-001**: `internal/api`, `internal/service` and `internal/mcp` MUST NOT import `internal/repository/sqlcgen`. Issues: [#275](https://github.com/webwiebe/funnelbarn/issues/275). Tests: `internal/archtest/archtest_test.go::TestArchitecture`.
- **FR-002**: `internal/repository` MUST NOT import `internal/service`, `internal/api` or `internal/ports`; `internal/domain` MUST NOT import `internal/repository`; `internal/ports` MUST NOT import `internal/repository`, `internal/service`, `internal/api` or `internal/command`; `internal/api`, `internal/mcp` and `internal/service` MUST NOT import `internal/repository`; `internal/environment`, the one internal package `internal/domain` imports, MUST import no application layer. Issues: [#275](https://github.com/webwiebe/funnelbarn/issues/275). Tests: `internal/archtest/archtest_test.go::TestArchitecture`.
- **FR-003**: Schema changes MUST be goose migrations in `internal/repository/migrations`, applied at start-up, and the embedded schema version MUST equal the newest migration. Issues: none. Tests: `internal/repository/readonly_test.go::TestEmbeddedSchemaVersionIsNewestMigration`.
- **FR-004**: The generated query code in `internal/repository/sqlcgen` MUST equal the output of `sqlc generate`; CI fails on any difference. Issues: none. [inferred]
- **FR-005**: Repository tests MUST use a real SQLite database. Issues: none. Tests: `internal/repository/store_funnels_test.go::TestStore_CreateFunnel_WithSteps`.
- **FR-006**: API handlers MUST be tested through the HTTP stack with a real store. Issues: none. Tests: `internal/api/golden_test.go::TestGoldenAPI`.

### Frontend architecture

- **FR-007**: Components MUST sit in namespace directories under `web/src/components` (`shell`, `charts`, `ui`, `wizards` and others), and pages in `web/src/pages`. Issues: none. [inferred]

### CI quality gates

- **FR-008**: CI MUST fail on unformatted Go code, `go vet` findings and `staticcheck` findings. Issues: none. [inferred]
- **FR-009**: CI MUST run the Go tests with `-race` and fail when per-package or total coverage falls below the floors in `scripts/coverage-baseline.txt` (`internal/service` 74, `internal/repository` 74, total 64). Issues: none. [inferred]
- **FR-010**: CI MUST fail on any golangci-lint finding, in the root module and in the `sdks/go`, `sdks/go/openfeature` and `sdks/go-bugbarn` modules. Issues: [#273](https://github.com/webwiebe/funnelbarn/issues/273).
- **FR-011**: CI MUST run `tsc --noEmit`, the oxlint ratchet (`web/scripts/oxlint-ratchet.mjs`, baseline 0) and `vitest` with coverage floors for the web app. Issues: [#196](https://github.com/webwiebe/funnelbarn/issues/196). [inferred]
- **FR-012**: The gate scripts MUST have tests that run in CI. Issues: none. Tests: `scripts/test_deploy_graph.py`.
- **FR-013**: The testing deploy MUST build only after a green CI run, and E2E failures block promotion to staging. A failed post-deploy check on testing blocks it too, and every job before the production promotion MUST be able to stop it. Issues: [#638](https://github.com/webwiebe/funnelbarn/issues/638). Tests: `scripts/test_deploy_graph.py::DeployGraphTest.test_build_requires_ci_success`, `scripts/test_deploy_graph.py::DeployGraphTest.test_no_job_can_fail_without_stopping_promotion`, `scripts/test_deploy_graph.py::DeployGraphTest.test_staging_waits_for_e2e`, `scripts/test_deploy_graph.py::SpecMatchesMechanismTest.test_spec_still_claims_e2e_blocks_staging` (this spec must keep the sentence "E2E failures block promotion to staging").
- **FR-014**: A feature slice under `internal/features/<name>` MUST NOT import another slice, `internal/api`, `internal/mcp`, `internal/service`, `internal/ports`, `internal/command` or `internal/repository`, and `internal/domain` MUST NOT import a slice. Issues: none. Tests: `internal/archtest/archtest_test.go::TestArchitecture`, `::TestSliceViolations`.
- **FR-015**: A push to `main` MAY skip `go-quality`, `go-test`, `go-sdk`, `frontend-lint` and `frontend-test` only when the commit merged a pull request from this repository, its tree equals that pull request's head, the head contained the previous commit on `main`, and all five succeeded on it. Any doubt, an API error included, runs them; `secret-scan` always runs. Issues: [#687](https://github.com/webwiebe/funnelbarn/issues/687). Tests: `scripts/test_ci_tree_proven.py`.

---

## Non-Goals

- This spec does not introduce a new database engine. SQLite remains.
- This spec does not change the ingest spool architecture.
- This spec does not add a REST framework or replace `net/http`.
- Full 100% test coverage is not required; the floors are minimums.

## Drift

| Claim | Source | Tree |
|---|---|---|
| Handlers (`internal/api`, `internal/ingest`, `cmd`) call only services | Layered Structure rules | `internal/api` and `internal/mcp` no longer import `internal/repository` outside tests; the entity, filter and result types, the `APIKeyScope*` constants and the validation helpers live in `internal/domain`. Handlers no longer call a repository: instance settings, recording settings, geo anonymization, session distributions, web sessions and IAMBarn users go through `internal/service`. Only `s.db.Ping` (health probe) and `s.commands.Submit` (command bus) stay direct. `internal/archtest/archtest.go` enforces the `sqlcgen` ban and that `api`, `mcp`, `service` and `ports` do not import `internal/repository` |
| Migrations, queries and generated code live in `internal/db/{migrations,queries,generated}` | Package Layout | They live in `internal/repository/{migrations,queries,sqlcgen}`, with `sqlc.yaml` in `internal/repository` |
| Migration files are named `000001_initial_schema.sql` | Migration Tooling | Names have five digits, for example `00040_funnel_conversion_window.sql` |
| `goose up` and `goose down` are available as a CLI subcommand | Migration Tooling | `goose.Up` runs in `internal/repository/db.go` at start-up; no `goose` subcommand exists in `cmd/` |
| Repository tests use `:memory:` SQLite | Unit Tests | Tests open a temp-file database (`repository.Open(filepath.Join(t.TempDir(), "test.db"))`); the write and read pools of an in-memory database alias each other (spec 012) |
| Every service and repository function has a unit test | Unit Tests | not established |
| Code is grouped by feature, one folder per feature (estate architecture standard, `File and folder structure`) | Package Layout | Migration in progress: the slices under `internal/features` are `widgets`, `segments`, `agents` and `abtests`; the other features still live across `internal/api`, `internal/service`, `internal/repository` and `internal/ports` |
| Files stay under about 200 lines | Style | `MAX_FILE_LINES=500` in `scripts/go-quality-gates.sh` (internal, cmd and sdks) and oxlint `max-lines` 500 in `web/.oxlintrc.json` |
| `pages/ABTests.tsx` exists, `lib/hooks/` holds custom hooks | Frontend layout | Neither exists |
| `lib/api.ts` is the only file that calls `fetch` | Frontend rules | `fetch(` appears in `App.tsx`, `lib/bugbarn.ts`, `lib/projects.tsx`, `lib/analytics.ts` and `pages/Live.tsx` as well |
| Each component file exports exactly one default component | Frontend rules | not established |
| Vitest coverage fails under 80 percent (and 70 percent in the CI table) | Unit Tests and CI table | `web/vite.config.ts` pins lines 66, statements 63, functions 56, branches 63; the per-file gate adds a floor per source file |
| Lint is `golangci-lint run ./...`, with 120 findings in the soak | CI table | Findings reached zero and `golangci-lint run ./...` is a blocking step in `go-quality` (#273) |
| Coverage fails below 70 percent on `service/` and `repository/` | CI table | Per-package floors are 74 and 74 in `scripts/coverage-baseline.txt`, plus a total floor of 64 |
| `sqlc vet` checks the generated code | CI table | CI runs `sqlc generate` and `git diff --exit-code` on `internal/repository/sqlcgen` |
| `vite build` runs in the frontend quality job | CI table | `ci.yml` does not build the web app; `deploy/docker/web.Dockerfile` runs the build when the image is made |
| Quality jobs `backend-quality` and `frontend-quality` run in parallel | Pipeline Structure | `ci.yml` has `go-quality`, `go-test`, `go-sdk`, `frontend-lint` and `frontend-test`; `build-and-test.yml` starts on a successful CI run (`workflow_run`) |
| Deployment setup includes litestream | Non-Goals | Litestream is still in `deploy/docker/` and the writer manifests |

## Proof contract

- [ ] `make regress` passes `TestArchitecture` on the current tree, and the rule engine reports a violation for a synthetic bad import (`internal/archtest/archtest_test.go::TestRuleEngine`).
- [ ] The CI run of a pull request that worsens a coverage floor, a complexity limit or a file length limit is red.
- [ ] A commit to `main` whose CI run is red produces no testing deploy (`scripts/test_deploy_graph.py::DeployGraphTest.test_build_requires_ci_success`).
- [ ] A red E2E run leaves staging unchanged (`scripts/test_deploy_graph.py::DeployGraphTest.test_staging_waits_for_e2e`).

## Sources

- `internal/archtest/archtest.go`, `scripts/go-quality-gates.sh`, `scripts/coverage-baseline.txt`
- `.github/workflows/ci.yml`, `.github/workflows/build-and-test.yml`, `web/vite.config.ts`
- `internal/repository/db.go`, `internal/repository/sqlc.yaml`
