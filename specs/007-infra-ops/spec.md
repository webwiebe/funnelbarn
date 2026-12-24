# Spec 007: Infrastructure Hardening + Ops Runbook

**Spec**: `specs/007-infra-ops/`
**Status**: Shipped
**Last verified against the tree**: 2026-10-17 at `ea1b0e6`
**Issues**: #610, #628, #630
**Principles touched**: VIII

## Purpose

Every Kubernetes container declares resource requests and limits plus health probes, and `deploy/RUNBOOK.md` documents the operations an on-call person needs.

## Functional Requirements

- **FR-001**: Every service container in `deploy/k8s/{production,staging,testing}` (`deployment.yaml`, `reader-statefulset.yaml`, `web-deployment.yaml`) MUST declare resource requests and limits. Issues: none. [inferred]
- **FR-002**: The writer container MUST declare a liveness and a readiness probe on `/api/v1/health`. Issues: none. [inferred]
- **FR-003**: The reader container MUST declare a liveness probe on `/api/v1/health` and a readiness probe on `/api/v1/ready`. Issues: none. [inferred]
- **FR-004**: The web container MUST declare liveness and readiness TCP probes on port 3000. Issues: none. [inferred]
- **FR-005**: Production limits MUST be at least the staging and testing limits for the writer. Issues: none. [inferred]
- **FR-006**: `deploy/RUNBOOK.md` MUST cover backup and restore, production deploy, rollback, database inspection, log access and emergency shutdown. Issues: none. [inferred]
- **FR-007**: Production writer and reader pods MUST carry the label `resources.wiebe.xyz/keep-requests: allow`, so the cluster's `lower-cpu-requests` Kyverno policy keeps their declared CPU request. Issues: #610.
- **FR-008**: The production writer memory limit MUST be at least 1Gi: the page cache counts against it, and every MCP read runs on the writer under the reader's 30 s forward timeout. Issues: #628.
- **FR-009**: The agent reports (`agents_scoreboard`, `agents_lead_times`) MUST read their events from the covering partial index `idx_events_agent_report` (migration 00044), so a cold cache costs the index pages instead of one table lookup per project event, and MUST log the time of the read, the join and the computation. Issues: #630. Tests: `internal/features/agents/query_plan_test.go::TestAgentEventsQuery_ReadsOnlyTheCoveringIndex`.
- **FR-010**: Every liveness and readiness probe in `deploy/k8s/*` MUST set `timeoutSeconds` to 3 or more and `failureThreshold` to 3 or more, so one stall of the node (ssd2 stalls for a few seconds now and then) never marks a pod unready or restarts it. An unset `timeoutSeconds` is the kubelet default of 1 second and fails this. Issues: #641. Tests: `scripts/test_probe_budget.py::ProbeBudgetTest::test_a_single_stall_never_flips_a_pod`.
- **FR-011**: The writer MUST try its single write connection every 5 seconds and log at Error, with the fingerprint `write connection held`, when it is not free within 5 seconds, naming the wait and the background jobs running then (page indexer, maintenance step). An Error is what opens a BugBarn issue. Every 10 minutes it also logs `write connection waits` at Info with the longest of the waits it saw; a hold shorter than the time between two tries can be missed. Tests: `internal/writewatch/writewatch_test.go`, `internal/writewatch/window_test.go`.

## Drift

| Claim | Source | Tree |
|---|---|---|
| Both probes use `/api/v1/health` | Original task | Readers use `/api/v1/ready` for readiness (`reader-statefulset.yaml` in each environment) |
| Production writer requests 100m CPU and 64Mi memory, limits 500m and 256Mi | Original task example | Production writer requests 100m CPU and 128Mi, limits 1500m CPU since #610 and 1Gi memory since #628 (`deploy/k8s/production/deployment.yaml`), and each production reader limits 1500m CPU since #610 (`deploy/k8s/production/reader-statefulset.yaml`); staging limits 128Mi, testing limits 250m CPU and 128Mi |
| Production applies a `pvc.yaml` with its kustomization | Original task | Production does not declare its data claim since #612: the kustomization has no `pvc.yaml`, the workloads reference `funnelbarn-data-ssd2` (owned by k3s-infra#213) and the old `funnelbarn-data` claim is left alone (`deploy/RUNBOOK.md`, "Volumes and queue in production"); staging and testing still apply their own `pvc.yaml` |
| Three deployment files, one per environment | Original task | Each environment also has `reader-statefulset.yaml` and `web-deployment.yaml`, and production adds `ingressroute-f-wildcard.yaml` |
| The runbook has 6 sections | Acceptance criteria | `deploy/RUNBOOK.md` has sections 1 to 6 plus 2b, 2d and 4b; there is no section 2c heading at level 2 (it is a level 3 heading under 2b) |
| Backup restore uses Litestream S3 replication | Original task | Holds; `deploy/docker/litestream.yml` and the writer manifests set `LITESTREAM_*` variables. Retention is 168h with a 24h snapshot interval, which keeps 6 to 7 days |

## Proof contract

- [ ] `grep -c 'livenessProbe\|readinessProbe'` on each deployment, statefulset and web manifest returns 2.
- [ ] Each of the 6 required runbook sections has a heading in `deploy/RUNBOOK.md`.
- [ ] Every probe has `timeoutSeconds` and `failureThreshold` of at least 3 (`scripts/test_probe_budget.py`).
- [ ] The post-deploy version smoke passes on the writer and a reader (`scripts/test_version_smoke.py::DeployWiringTest.test_every_environment_runs_the_smoke_on_writer_and_reader`).

## Sources

- `deploy/k8s/*/deployment.yaml`, `deploy/k8s/*/reader-statefulset.yaml`, `deploy/k8s/*/web-deployment.yaml`, `deploy/RUNBOOK.md`
