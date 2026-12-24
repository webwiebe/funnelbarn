# FunnelBarn Operations Runbook

Cluster host: `layer7.wiebe.xyz` (k3s), SSH user: `deployer`

Namespaces:
- Production: `funnelbarn-production`
- Staging: `funnelbarn-staging`
- Testing: `funnelbarn-testing`

---

## 1. Backup & Restore (Litestream)

Litestream replicates the SQLite database continuously to Cloudflare R2, bucket `barn-backups`
(endpoint `https://354b481466ca4280c50f2fb8cf9e3d45.eu.r2.cloudflarestorage.com`, region `auto`).

Replica paths per environment:
- Production: `funnelbarn/litestream/production/funnelbarn.db`
- Staging: (not configured — no Litestream env vars in staging manifest)
- Testing: (not configured — no Litestream env vars in testing manifest)

From 2026-11-06 06:59Z the replica keeps 6 to 7 days: `retention: 168h` with a
snapshot every 24h. The window is shorter until then. On 2026-11-02 at about
14:00Z the 10-26 snapshot ages out and takes everything before the 10-31 06:59Z
snapshot, so the window drops to about 55 hours and grows by an hour per hour
from there. After that drop, no point before 10-31 06:59Z can be restored.

A restore starts at the newest snapshot before the target and replays the WAL after
it, so replay stays at about a day of writes. The Restore Proof workflow
(`scripts/restore-proof.sh`) restores the replica into a throwaway Job in the
production namespace and compares row counts with production. It runs every
Wednesday at 11:43Z and on dispatch, and a failed run opens a `RestoreProofFailed`
issue in BugBarn. Dispatching it with `simulate_failure` fails it before any restore
or exec and sends the same report with `simulated: true`, to prove that path. Production
data stays on layer7, and IP records stay out of testing.

### List available restore points

```sh
# SSH into the cluster host, then list snapshots and WAL segments for the production replica:
ssh deployer@layer7.wiebe.xyz

litestream snapshots \
  -config /etc/litestream.yml \
  s3://barn-backups/funnelbarn/litestream/production/funnelbarn.db

# List WAL segments (for point-in-time inspection):
litestream wal \
  -config /etc/litestream.yml \
  s3://barn-backups/funnelbarn/litestream/production/funnelbarn.db
```

You must supply the R2 credentials via environment variables. Litestream reads
`LITESTREAM_*`, but the values now live under the `FUNNELBARN_R2_*` keys of the
Kubernetes secret (one token shared with the recordings store):

```sh
export LITESTREAM_ACCESS_KEY_ID=$(sops -d deploy/k8s/production/secret.yaml \
  | yq -r '.stringData.FUNNELBARN_R2_ACCESS_KEY_ID')
export LITESTREAM_SECRET_ACCESS_KEY=$(sops -d deploy/k8s/production/secret.yaml \
  | yq -r '.stringData.FUNNELBARN_R2_SECRET_ACCESS_KEY')
```

### Restore to latest (or point-in-time)

To go back to the moment before a deploy, use the `-timestamp` value in that
deploy run's "Pre-deploy state" summary.

Scale down the service pod first to avoid write conflicts:

```sh
kubectl -n funnelbarn-production scale deployment/funnelbarn --replicas=0
kubectl -n funnelbarn-production rollout status deployment/funnelbarn
```

Run the restore (from the cluster host or any machine with network access to the S3 endpoint):

```sh
# Restore latest snapshot + WAL:
litestream restore \
  -config /etc/litestream.yml \
  -o /tmp/funnelbarn-restored.db \
  s3://barn-backups/funnelbarn/litestream/production/funnelbarn.db

# Restore to a specific point in time (RFC3339):
litestream restore \
  -config /etc/litestream.yml \
  -timestamp "2026-04-30T12:00:00Z" \
  -o /tmp/funnelbarn-restored.db \
  s3://barn-backups/funnelbarn/litestream/production/funnelbarn.db
```

### Validate the restore

```sh
sqlite3 /tmp/funnelbarn-restored.db "PRAGMA integrity_check;"
sqlite3 /tmp/funnelbarn-restored.db "SELECT count(*) FROM funnels;"
```

### Copy the restored database into the PVC

Exec into a temporary pod that mounts the PVC, copy the file, then scale back up:

```sh
# Spin up a debug pod mounting the existing PVC. Production data lives on ssd2
# (claim funnelbarn-data-ssd2, k3s-infra#213), so the pod needs its selector and toleration:
kubectl -n funnelbarn-production run db-restore --rm -it \
  --image=alpine --restart=Never \
  --overrides='{"spec":{"volumes":[{"name":"data","persistentVolumeClaim":{"claimName":"funnelbarn-data-ssd2"}}],"nodeSelector":{"topology.wiebe.xyz/link":"wan"},"tolerations":[{"key":"node-role.wiebe.xyz/remote","operator":"Equal","value":"true","effect":"NoSchedule"}],"containers":[{"name":"db-restore","image":"alpine","command":["sh"],"volumeMounts":[{"name":"data","mountPath":"/var/lib/funnelbarn"}]}]}}'

# Inside the pod, copy the restored file over the live db:
cp /tmp/funnelbarn-restored.db /var/lib/funnelbarn/funnelbarn.db
exit

# Scale the service back up:
kubectl -n funnelbarn-production scale deployment/funnelbarn --replicas=1
kubectl -n funnelbarn-production rollout status deployment/funnelbarn
```

---

## 2. Deploy Production

Production deploys are gated behind the `Deploy Production` GitHub Actions workflow (`deploy-production.yml`). It is manual-only (`workflow_dispatch`).

### Prerequisites

- The target version must already be validated on staging.
- The version tag (e.g. `v0.2.0`) must exist as a Docker image in GHCR (`ghcr.io/webwiebe/funnelbarn/service` and `ghcr.io/webwiebe/funnelbarn/web`).

### Steps

1. Go to **Actions → Deploy Production** in the GitHub repository.
2. Click **Run workflow**.
3. Fill in:
   - **Version to deploy** — e.g. `v0.2.0` (must match an existing GHCR image tag).
   - **Confirmed** — check the box to confirm the version is validated on staging. The workflow fails fast in the `preflight` job if this is left unchecked.
4. Click **Run workflow**.

Equivalent `gh` CLI invocation (note both inputs are required):

```sh
gh workflow run deploy-production.yml \
  -f production_version=v0.2.0 \
  -f confirmed=true
```

The workflow will:
- Verify the images exist in GHCR.
- Transfer K8s manifests to the cluster host via SSH.
- Pin the manifests to the release (`deploy/pin-release.sh`: image tag and `FUNNELBARN_VERSION`) and apply the kustomization.
- Wait for the writer, the readers and the web rollout (`--timeout=180s` each). If the rollout fails, it automatically triggers a rollback (see Section 3).
- Post a release marker to BugBarn.

### Manual equivalent (emergency use only)

```sh
ssh deployer@layer7.wiebe.xyz

VERSION=v0.2.0
NAMESPACE=funnelbarn-production
SERVICE_IMAGE=ghcr.io/webwiebe/funnelbarn/service
WEB_IMAGE=ghcr.io/webwiebe/funnelbarn/web

kubectl apply -k /tmp/funnelbarn-deploy/deploy/k8s/production
kubectl -n $NAMESPACE set image deployment/funnelbarn funnelbarn=${SERVICE_IMAGE}:${VERSION}
kubectl -n $NAMESPACE set image deployment/funnelbarn-web funnelbarn-web=${WEB_IMAGE}:${VERSION}
kubectl -n $NAMESPACE rollout status deployment/funnelbarn --timeout=180s
kubectl -n $NAMESPACE rollout status deployment/funnelbarn-web --timeout=180s
```

---

## 2b. Custom ingest domain (`f.<brand>` CNAME)

Consuming apps can front FunnelBarn under their own branded subdomain (e.g. BrandTrace uses
`f.brandtrace.net`) instead of exposing `funnelbarn.wiebe.xyz` in `<script>` tags and API calls. This
is handled generically at the edge — **no per-customer manifest change and no application config**.

**How it works.** `deploy/k8s/production/ingressroute-f-wildcard.yaml` is a Traefik `IngressRoute`
that matches any host of the form `f.<domain>` (`HostRegexp(`^f\..+$`)`) and routes `/sdk.js` (+ the
legacy `/sdk/funnelbarn.js`) to the web/nginx service and `/api/*` to the Go service. Traefik v3
issues a Let's Encrypt certificate per incoming SNI on-demand (`certResolver: letsencrypt`). This is
the same pattern the sibling barn tools use (`bt.*` for BrandTrace, `sb.*` for SpanBarn). Projects are
still resolved by API key + the `x-funnelbarn-project` header, so the custom host needs no app-side
mapping. There is no host→project resolution anywhere: the project's `domain` field is a display label
on the dashboard and routes nothing.

**Setup guide on the alias.** `GET https://f.<brand>/api/v1/setup/<slug>` hands back `https://f.<brand>`
in every endpoint and snippet; any other host gets `FUNNELBARN_PUBLIC_URL`. The alias is recognised from
`X-Forwarded-Host` (when the peer is trusted, see `FUNNELBARN_TRUSTED_PROXIES`) or `Host`, and must be
`f.` followed by a valid DNS name (`internal/api/setup.go`, `setupBaseURL`). The guide needs a dashboard
session, and the session cookie belongs to the dashboard host, so a browser on the alias gets a 401; the
MCP tool `get_setup_guide` always uses `FUNNELBARN_PUBLIC_URL`.

**Theme manifest.** `/.well-known/iambarn-theme.json` is exempt from the bare-host redirect, because
iambarn treats a 3xx as a failed fetch. A concrete per-host Ingress that serves the dashboard
(`f.bananasketch.nl`) must route that path to the Go service, as the canonical host does.

**Bare-host redirect.** Every other path on `f.<domain>` (the root `/`, or any stray browser
navigation) is routed to the Go service, which `301`-redirects it to `https://<domain>` — it strips
the `f.` label and sends the visitor to the app the host fronts (e.g. `https://f.profotograaf.nl/` →
`https://profotograaf.nl`). So `f.<brand>` doubles as a friendly link, not just a machine ingest
endpoint. The redirect lives in the Go app (`internal/api/server.go`) and fires for `GET`/`HEAD` on
any non-ingest path; the dashboard SPA is never exposed on customer domains.

**Co-located app collision (why the ingest routes run at `priority: 200`).** When the consuming app
is deployed on this *same* cluster and greedily claims all of its own subdomains, its IngressRoute
will otherwise swallow `f.<its-domain>` before FunnelBarn sees it. Real case: `profotograaf`'s app
(`profotograaf-production/profotograaf-profotograaf-subdomain`) matches `HostRegexp(^…\.profotograaf\.nl$)`
— i.e. *all* of `*.profotograaf.nl`, including `f.profotograaf.nl` — with priority up to 115 on `/api`.
FunnelBarn's ingest routes therefore run at **priority 200** so the reserved `f.` label wins ingest
regardless of any co-located app. The `f.` label is reserved for FunnelBarn; the root redirect stays
at `priority: 1`, so `f.<domain>/` still lands on a co-located app's own root (which is the point of
the redirect anyway). **The same collision breaks `sb.`/`bb.`/`iam.` on such a domain** — each barn
tool must assert its own prefix priority (or the app must exclude the reserved labels from its matcher).

**Debugging tip:** if `f.<domain>` 404s, `curl -sI` it and check whether the response is from your
cluster or the customer's edge. A `server: cloudflare` 404 with the host resolving into the *customer's*
Cloudflare zone means their DNS isn't pointed at the shared cluster yet (onboarding step 1). If it
resolves to the shared cluster and *still* 404s, hit the origin directly
(`curl -k --resolve f.<domain>:443:<cluster-ip> https://f.<domain>/api/v1/health`) — a 404 there is a
Traefik routing collision with a co-located app (see the priority note above).

**Onboarding a customer (one-time, DNS side only):**

1. Point `f.<brand>` at the shared cluster — a CNAME to the same target the customer's other barn
   subdomains (`bt.<brand>`, `sb.<brand>`) already use. Port 80 must reach Traefik for that host so
   the HTTP-01 ACME challenge can validate and the per-SNI cert can issue.
2. Install the snippet against the custom host: `<script src="https://f.<brand>/sdk.js"
   data-api-key="…" data-project-name="…" defer></script>`. The SDK derives its endpoint from the
   script's own origin, so events go to `https://f.<brand>/api/v1/events` automatically.
3. Verify (see checks in Section 2c below).

Only `/sdk.js` and `/api/*` are exposed on customer domains — the dashboard SPA is not.

### 2c. Verify a custom ingest domain

```sh
curl -sI https://f.<brand>/sdk.js            # expect HTTP 200 (served by nginx)
curl -sI https://f.<brand>/api/v1/health     # expect HTTP 200 (Go service)
curl -sI https://f.<brand>/                  # expect HTTP 301 → https://<brand> (bare-host redirect)
```

Then load a page embedding the snippet and confirm in the browser console that `window.funnelbarn`
initializes and a `track()` POST to `https://f.<brand>/api/v1/events` returns 2xx. Event volume for
the project should appear on the dashboard within a minute.

---

## 2d. MCP resource registration (IAMBarn)

The MCP endpoint (`/api/v1/mcp`) is an OAuth resource server: IAMBarn only issues an access token
scoped to it when a client's `resource_identifier` exactly equals `FUNNELBARN_MCP_RESOURCE_URL`.
The staging and production deploy jobs run `deploy/iambarn/register-mcp-resource.sh <env>` before
the rollout to keep that registration in sync (see `deploy/iambarn/README.md`). It is idempotent
and safe to re-run. Testing has no OIDC configured, so it is skipped there.

To register or verify by hand:

```sh
IAMBARN_ADMIN_TOKEN=$(sops -d --extract '["stringData"]["IAMBARN_ADMIN_TOKEN"]' deploy/k8s/staging/secret.yaml) \
IAMBARN_URL=https://iam.staging.wiebe.xyz \
CLIENT_ID=$(sops -d --extract '["stringData"]["FUNNELBARN_OIDC_CLIENT_ID"]' deploy/k8s/staging/secret.yaml) \
RESOURCE_URL=https://funnelbarn.staging.wiebe.xyz/api/v1/mcp \
  deploy/iambarn/register-mcp-resource.sh staging
```

If it fails after a deploy, MCP clients get a working OAuth discovery/authorize flow but the token
exchange fails because the token's `resource` does not match any client. Re-run the script by
hand with the same inputs the workflow uses (see `deploy/SECRETS.md` for `IAMBARN_ADMIN_TOKEN`).

**Sign-in scopes.** Dashboard sign-in requests `openid profile email offline_access groups roles`
(`requestedScopes()` in `internal/auth/oidc.go`). `groups` and `roles` carry the claims the sign-in
check and the admin routes read; IAMBarn stops emitting them without the scope once
`IAM_STRICT_CLAIM_SCOPES` is on. IAMBarn rejects an authorize request for a scope the client has not
registered (`offline_access` is exempt), which would turn every sign-in into an error page. The same
script therefore checks that the client lists `openid profile email groups roles` and fails the
deploy before the rollout, naming the missing scopes. IAMBarn migration 00052 registered `groups`
and `roles` on every interactive client that existed then. A client created later, or one that
fails this check, needs those scopes added on its IAMBarn client record before the deploy is re-run.

---

## 3. Rollback

### Automatic rollback

The `deploy-production.yml` workflow has an automatic rollback step (`if: failure()`). Before the apply, it records the revision that the writer, the web Deployment and the reader StatefulSet each run (`deploy/restore-revision.sh record`, printed in the "Record restore point and detect migrations" log). If a `rollout status` call or the smoke check fails, it runs for each of them:

```sh
sh deploy/restore-revision.sh restore funnelbarn-production deployment/funnelbarn <recorded>
sh deploy/restore-revision.sh restore funnelbarn-production deployment/funnelbarn-web <recorded>
sh deploy/restore-revision.sh restore funnelbarn-production statefulset/funnelbarn-reader <recorded>
```

A workload still on its recorded revision is left alone: the apply never
changed it, and a plain `rollout undo` would step back past the release that
was running (issue #396). Otherwise it runs `rollout undo --to-revision=<recorded>`.

It skips the rollback when the release carries a migration (see the step's log).
The run goes red and the next step opens a `RollbackRefused` issue in BugBarn.
Litestream keeps the restore point for 6 to 7 days, so act on that issue within
the week.
On the release that introduced the readers the StatefulSet had no revision to
record, so its restore fails. Follow "Back to a single process" below.

### Manual rollback

SSH into the cluster host and undo the last rollout:

```sh
ssh deployer@layer7.wiebe.xyz

# Roll back both deployments to the previous ReplicaSet:
kubectl -n funnelbarn-production rollout undo deployment/funnelbarn
kubectl -n funnelbarn-production rollout undo deployment/funnelbarn-web

# Confirm the rollback completed:
kubectl -n funnelbarn-production rollout status deployment/funnelbarn
kubectl -n funnelbarn-production rollout status deployment/funnelbarn-web

# Check which image version is now running:
kubectl -n funnelbarn-production get deployment funnelbarn \
  -o jsonpath='{.spec.template.spec.containers[0].image}'
```

### Roll back to a specific revision

```sh
# List revision history:
kubectl -n funnelbarn-production rollout history deployment/funnelbarn

# Roll back to revision 3:
kubectl -n funnelbarn-production rollout undo deployment/funnelbarn --to-revision=3
```

Note: `revisionHistoryLimit: 2` is set on all deployments, so only the two most recent ReplicaSets are kept.

### Readers and writer (spec 012)

The service runs as two workloads:

- `deployment/funnelbarn`, the writer (1 replica, `FUNNELBARN_MODE=writer`). It owns the
  write connection, drains the Valkey queues, runs maintenance and Litestream, and is
  reached through the `funnelbarn-writer` Service.
- `statefulset/funnelbarn-reader`, the readers (2 replicas). The public `funnelbarn`
  Service, and with it the ingress and the `f.<domain>` routes, selects the readers.

Volumes and queue in production (since the ssd2 move, k3s-infra#213, #612):

- The data volume is the claim `funnelbarn-data-ssd2` (static volume `ssd2-funnelbarn-data`
  on node ssd2). k3s-infra owns it; `deploy/k8s/production` does not declare it, and the
  writer and both readers only reference it by name.
- The old claim `funnelbarn-data` (local-path on layer7, volume reclaim policy `Retain`)
  is not part of the kustomization any more, so a deploy neither re-creates nor changes
  it. No pod mounts it. It still holds the database as it was at the move, including the
  five events of the layer7 window that were never imported into the ssd2 database.
  Deleting it is the owner's call, after the 11-28 hold; the volume stays on disk when the
  claim is deleted because of `Retain`.
- The bookkeeping command queue is the shared Valkey, Service `valkey-primary` in the
  namespace `shared-production` (k3s-infra, ACL user `funnelbarn`). The namespace
  `funnelbarn-production` runs no Valkey of its own. `FUNNELBARN_REDIS_QUEUE_URL` in the
  production SOPS file points at it.

Roll the readers back with:

```sh
kubectl -n funnelbarn-production rollout undo statefulset/funnelbarn-reader
kubectl -n funnelbarn-production rollout status statefulset/funnelbarn-reader
```

Readers keep serving while the writer is down: ingest, recordings and evaluations
queue in Valkey and land when the writer is back. Dashboard edits fail with 502
(`writer unavailable`) until then.

### Back to a single process

When the readers themselves are the problem, send all traffic to the writer. A
writer serves every route itself and keeps draining the queues.

```sh
NS=funnelbarn-production
kubectl -n $NS patch service funnelbarn --type merge \
  -p '{"spec":{"selector":{"app.kubernetes.io/name":"funnelbarn"}}}'
kubectl -n $NS scale statefulset/funnelbarn-reader --replicas=0
kubectl -n $NS get endpoints funnelbarn
```

The next deploy restores the split. Revert the reader change in git first if it
should stay off.

### Reader spools after scaling down

Each reader buffers to `/var/lib/funnelbarn/readers/<pod>/spool` while Valkey is
unreachable, and forwards that spool once Valkey is back. A reader removed by a scale
down (or by the steps above) leaves its spool behind. Before scaling down, check that
the spools are empty:

```sh
kubectl -n funnelbarn-production exec deploy/funnelbarn -c funnelbarn -- \
  sh -c 'ls -la /var/lib/funnelbarn/readers/*/spool'
```

A spool left behind is picked up again when a reader with that pod name returns, so
scaling back up recovers it.

---

## 4. Database Inspection

The SQLite database lives at `/var/lib/funnelbarn/funnelbarn.db` inside the service pod. The service deployment uses `strategy: Recreate`, so there is always at most one pod running.

### Find the running pod

```sh
kubectl -n funnelbarn-production get pods -l app.kubernetes.io/name=funnelbarn
```

### Exec in and run SQLite queries

```sh
POD=$(kubectl -n funnelbarn-production get pods \
  -l app.kubernetes.io/name=funnelbarn \
  -o jsonpath='{.items[0].metadata.name}')

kubectl -n funnelbarn-production exec -it $POD -- \
  sqlite3 /var/lib/funnelbarn/funnelbarn.db
```

Useful queries inside the sqlite3 shell:

```sql
-- List tables:
.tables

-- Row counts:
SELECT count(*) FROM funnels;
SELECT count(*) FROM funnel_steps;
SELECT count(*) FROM events;

-- Database integrity check:
PRAGMA integrity_check;

-- WAL size:
PRAGMA wal_checkpoint(TRUNCATE);
```

### Staging / Testing

Replace `funnelbarn-production` with `funnelbarn-staging` or `funnelbarn-testing` as needed.

---

## 4b. Recovering dead-lettered events

An event the worker cannot persist after `FUNNELBARN_WORKER_MAX_RETRIES`
attempts is appended to `deadletter.ndjson` in the spool directory rather than
discarded. The dominant cause is an event that names no project: an
instance-wide API key sent without an `x-funnelbarn-project` header leaves
`project_id` empty, and `events.project_id` is `NOT NULL REFERENCES
projects(id)`, so the insert fails the foreign key every time. (The ingest
endpoint now rejects those with a 400 up front, so new traffic no longer
reaches this state — this is for recovering what was already dropped.)

Check what is sitting there:

```sh
kubectl -n funnelbarn-production exec deploy/funnelbarn -- \
  sh -c 'wc -l "$FUNNELBARN_SPOOL_DIR/deadletter.ndjson"'
```

Preview a replay without writing anything:

```sh
kubectl -n funnelbarn-production exec deploy/funnelbarn -- \
  funnelbarn replay-dead-letter --project=<slug> --dry-run
```

Then replay for real. Records that carry their own project slug are
re-attributed to it; `--project` supplies one for the records that do not:

```sh
kubectl -n funnelbarn-production exec deploy/funnelbarn -- \
  funnelbarn replay-dead-letter --project=<slug>
```

Both commands print `{"records":N,"replayed":N,"skipped":N,"dry_run":bool}`.
The file is truncated only when `skipped` is `0`, so a partial run can be
retried safely — persistence is idempotent on `ingest_id`, and already-stored
events are skipped rather than duplicated.

> Only pass `--project` when you know the events belong to that project.
> Attributing them to the wrong one is worse than leaving them dead-lettered.

---

## 4c. Volume drop alert

The log line `volume drop: <project> production events under a tenth of the 7-day
baseline` means the project's production events stored in the last 24 hours fell under a
tenth of the median of the same 24 hours over the prior 7 days. It logs at Error, so it
opens a BugBarn issue for that project. It logs once per drop. The writer checks once an
hour and keeps open drops in the instance setting `volume_drop_open`, so a restart does
not repeat the line. A drop closes once the project is back at a fifth of its baseline,
and a later fall logs again. Losing the setting repeats the line once for each open drop.

A project needs a median of at least 50 events a day and events on at least 6 of
the 7 days. Smaller and newer projects raise nothing, and neither do test or
development rows. `agents` is left out by name in `internal/volumedrop`, because
it falls whenever the rig goes quiet.

Check in this order:

1. Whether the project's scheduled E2E ran on time. E2E rows on `pensioenfeest` and
   `iambarn` are tagged `production` and make up most of their volume, so a late or
   failed run looks like a drop.
2. Whether other projects fell at the same time. One project points at its tracker
   or site. Several point at ingest: read Traefik's log while it is happening, it
   keeps about an hour.

The line's `hour` attribute is the hour the drop was found in. The writer stores the
last hour it evaluated in the instance setting `volume_drop_last_hour`, and after a
failed read or a restart it evaluates every hour since, up to 24. So `hour` can sit a
few hours before the line's timestamp.

Two more Error lines come from the check itself:

- `volume drop: check has evaluated no hour for 3 hours` means its reads keep failing.
  A failed read logs Warn and retries every 10 minutes; `err` on either line gives the
  cause. Until a read succeeds, no drop is reported.
- `volume drop: hours skipped past the catch-up limit` means more than 24 hours went
  unevaluated. `hours` says how many and `first_evaluated` where evaluation resumed.
  A drop that started and recovered inside the skipped hours is not reported.

---

## 5. Log Access

### Tail service logs (production)

```sh
kubectl -n funnelbarn-production logs -f \
  -l app.kubernetes.io/name=funnelbarn \
  --tail=100
```

### Tail web (Next.js) logs (production)

```sh
kubectl -n funnelbarn-production logs -f \
  -l app.kubernetes.io/name=funnelbarn-web \
  --tail=100
```

### Previous container logs (after a crash/restart)

```sh
POD=$(kubectl -n funnelbarn-production get pods \
  -l app.kubernetes.io/name=funnelbarn \
  -o jsonpath='{.items[0].metadata.name}')

kubectl -n funnelbarn-production logs $POD --previous
```

### All namespaces at once

```sh
# Service logs across all environments:
for ns in funnelbarn-production funnelbarn-staging funnelbarn-testing; do
  echo "=== $ns ==="
  kubectl -n $ns logs -l app.kubernetes.io/name=funnelbarn --tail=20 2>/dev/null || echo "(no pods)"
done
```

### Staging / Testing

Replace `funnelbarn-production` with `funnelbarn-staging` or `funnelbarn-testing`.

---

## 6. Emergency Shutdown

Scale all deployments in a namespace to zero replicas. This stops all traffic immediately without deleting any resources.

### Scale down production

```sh
ssh deployer@layer7.wiebe.xyz

kubectl -n funnelbarn-production scale deployment/funnelbarn --replicas=0
kubectl -n funnelbarn-production scale statefulset/funnelbarn-reader --replicas=0
kubectl -n funnelbarn-production scale deployment/funnelbarn-web --replicas=0

# Confirm pods are terminated:
kubectl -n funnelbarn-production get pods
```

### Scale back up

```sh
kubectl -n funnelbarn-production scale deployment/funnelbarn --replicas=1
kubectl -n funnelbarn-production scale statefulset/funnelbarn-reader --replicas=2
kubectl -n funnelbarn-production scale deployment/funnelbarn-web --replicas=1

kubectl -n funnelbarn-production rollout status deployment/funnelbarn
kubectl -n funnelbarn-production rollout status deployment/funnelbarn-web
```

### Shutdown staging or testing

```sh
NAMESPACE=funnelbarn-staging  # or funnelbarn-testing

kubectl -n $NAMESPACE scale deployment/funnelbarn --replicas=0
kubectl -n $NAMESPACE scale statefulset/funnelbarn-reader --replicas=0
kubectl -n $NAMESPACE scale deployment/funnelbarn-web --replicas=0
```

### Full namespace lockdown (remove ingress)

To stop external traffic while keeping pods running for inspection:

```sh
kubectl -n funnelbarn-production delete ingress funnelbarn
# Restore with:
kubectl -n funnelbarn-production apply -f /tmp/funnelbarn-deploy/deploy/k8s/production/ingress.yaml
```
