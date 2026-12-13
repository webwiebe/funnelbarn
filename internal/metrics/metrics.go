package metrics

import (
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	// HTTP layer
	HTTPRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "funnelbarn_http_requests_total",
		Help: "Total HTTP requests by method, path, and status code.",
	}, []string{"method", "path", "status"})

	HTTPLatency = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "funnelbarn_http_request_duration_seconds",
		Help:    "HTTP request latency.",
		Buckets: prometheus.DefBuckets,
	}, []string{"method", "path"})

	// Stalls. The node's disk and the shared Valkey stall now and then; these
	// show how often and for how long, so the alert threshold comes from data.
	//
	// ValkeyCallSeconds is the round trip of one Valkey call, by op. Receive is
	// left out, because it blocks by design.
	ValkeyCallSeconds = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "funnelbarn_valkey_call_seconds",
		Help:    "Round trip of one Valkey call, by operation.",
		Buckets: []float64{0.001, 0.005, 0.025, 0.1, 0.25, 0.5, 1, 2, 3, 5, 10},
	}, []string{"op"})

	// ValkeyTimeouts counts Valkey calls that ran out of time, by op.
	ValkeyTimeouts = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "funnelbarn_valkey_timeouts_total",
		Help: "Valkey calls that ran out of time, by operation.",
	}, []string{"op"})

	// HealthPingSeconds is how long the database ping behind /api/v1/health
	// took. The probes call it every few seconds, so it samples the disk
	// without a scan of its own.
	HealthPingSeconds = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "funnelbarn_health_ping_seconds",
		Help:    "Duration of the database ping behind the health and ready probes.",
		Buckets: []float64{0.001, 0.005, 0.025, 0.1, 0.25, 0.5, 1, 2, 3, 5, 10},
	})

	// Ingest pipeline
	EventsIngested = promauto.NewCounter(prometheus.CounterOpts{
		Name: "funnelbarn_events_ingested_total",
		Help: "Total events accepted into the ingest queue.",
	})

	IngestQueueDepth = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "funnelbarn_ingest_queue_depth",
		Help: "Current number of events waiting in the in-memory ingest queue.",
	})

	// EventsRejected counts events refused at the ingest edge, labeled by
	// "reason". "unattributed" means the request carried no resolvable project
	// (a global API key with no x-funnelbarn-project header), which the worker
	// could only ever fail to insert against the events.project_id foreign key.
	EventsRejected = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "funnelbarn_events_rejected_total",
		Help: "Total events rejected at the ingest edge, labeled by reason.",
	}, []string{"reason"})

	// SessionsFingerprinted counts events that arrived without a usable session
	// ID and were assigned a server-derived fingerprint instead, labeled by
	// "reason" ("missing" or "invalid"). A client that stops sending session IDs
	// is otherwise invisible: the events keep landing and only the session
	// counts go wrong, which took three months to notice once.
	SessionsFingerprinted = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "funnelbarn_sessions_fingerprinted_total",
		Help: "Events assigned a server-derived session fingerprint, labeled by reason.",
	}, []string{"reason"})

	// Worker pipeline
	EventsProcessed = promauto.NewCounter(prometheus.CounterOpts{
		Name: "funnelbarn_events_processed_total",
		Help: "Total events successfully processed by the background worker.",
	})

	// EventErrors is labeled by "reason": "retry" for a processing failure
	// that will be retried, "dead_letter" for one that exhausted retries and
	// was written to the dead-letter spool, "unresolved_project" for one whose
	// project can never be resolved (dead-lettered immediately, since retrying
	// cannot help). All increment call sites must supply this label
	// (CounterVec requires it on every observation).
	EventErrors = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "funnelbarn_event_errors_total",
		Help: "Total events that failed processing, labeled by reason (retry vs dead_letter).",
	}, []string{"reason"})

	EventProcessingDuration = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "funnelbarn_event_processing_duration_seconds",
		Help:    "Time to process and persist a single event in the background worker.",
		Buckets: prometheus.DefBuckets,
	})

	EventsPurged = promauto.NewCounter(prometheus.CounterOpts{
		Name: "funnelbarn_events_purged_total",
		Help: "Total old events deleted by the retention purge job.",
	})

	SpoolQueueDepth = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "funnelbarn_spool_queue_depth",
		Help: "Approximate number of unprocessed event records in the spool.",
	})

	// Worker health signals (mirror the workerhealth detectors so they're
	// graphable trends in SpanBarn, not just discrete BugBarn issues).
	IngestPendingBytes = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "funnelbarn_ingest_pending_bytes",
		Help: "Unconsumed bytes in the active spool file (consumer backlog).",
	})

	IngestStalled = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "funnelbarn_ingest_stalled",
		Help: "1 when the ingest consumer is stalled (backlog not draining), else 0.",
	})

	GeoLookups = promauto.NewCounter(prometheus.CounterOpts{
		Name: "funnelbarn_geo_lookups_total",
		Help: "Total geo lookups attempted by the worker.",
	})

	GeoHits = promauto.NewCounter(prometheus.CounterOpts{
		Name: "funnelbarn_geo_hits_total",
		Help: "Total geo lookups that resolved a country.",
	})

	RecordingChunksDropped = promauto.NewCounter(prometheus.CounterOpts{
		Name: "funnelbarn_recording_chunks_dropped_total",
		Help: "Recording chunks refused at ingest because the user agent is a bot.",
	})

	// MisroutedRequests counts requests that did not match a route, labelled by
	// the canonical path they were meant for and whether they could be
	// recovered. Deliberately NOT labelled by origin or user agent: those are
	// attacker-controllable and unbounded, and one scanner would blow up the
	// series count. The identifying detail goes to the log line instead, which
	// is where you look once the counter tells you it is happening.
	MisroutedRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "funnelbarn_misrouted_requests_total",
		Help: "Requests that did not match a route, by canonical target path and outcome (redirected/unmatched).",
	}, []string{"path", "outcome"})

	DeadLetterBytes = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "funnelbarn_dead_letter_bytes",
		Help: "Size of the dead-letter file in bytes. Non-zero means events were dropped and never replayed.",
	})

	// External call instrumentation (R2 storage, IAMBarn, OIDC).
	R2Requests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "funnelbarn_r2_requests_total",
		Help: "Total R2 storage requests by operation and outcome.",
	}, []string{"operation", "outcome"})

	R2RequestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "funnelbarn_r2_request_duration_seconds",
		Help:    "R2 storage request latency by operation.",
		Buckets: prometheus.DefBuckets,
	}, []string{"operation"})

	IAMBarnRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "funnelbarn_iambarn_requests_total",
		Help: "Total IAMBarn requests by operation and outcome.",
	}, []string{"operation", "outcome"})

	IAMBarnRequestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "funnelbarn_iambarn_request_duration_seconds",
		Help:    "IAMBarn request latency by operation.",
		Buckets: prometheus.DefBuckets,
	}, []string{"operation"})

	OIDCRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "funnelbarn_oidc_requests_total",
		Help: "Total OIDC requests by operation and outcome.",
	}, []string{"operation", "outcome"})

	OIDCRequestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "funnelbarn_oidc_request_duration_seconds",
		Help:    "OIDC request latency by operation.",
		Buckets: prometheus.DefBuckets,
	}, []string{"operation"})

	// Business-level: flag evaluation (dashboard playground + SDK evaluate endpoint).
	// Labelled by "reason" only (DISABLED/TARGETING_MATCH/SPLIT/default/ERROR) — a
	// small fixed set — never by project or flag id, which are unbounded.
	FlagEvaluations = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "funnelbarn_flag_evaluations_total",
		Help: "Total flag evaluations by outcome reason.",
	}, []string{"reason"})

	FlagEvaluationDuration = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "funnelbarn_flag_evaluation_duration_seconds",
		Help:    "Duration of flag evaluation (assignment) calls.",
		Buckets: prometheus.DefBuckets,
	})

	// Business-level: funnel analysis.
	FunnelAnalysisDuration = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "funnelbarn_funnel_analysis_duration_seconds",
		Help:    "Duration of funnel analysis computation.",
		Buckets: prometheus.DefBuckets,
	})
)

// snapshotAgeDesc reports how old each in-memory snapshot is (internal/snapshot).
// The value is read at scrape time, so it keeps growing while a refresh is
// stuck in a database stall.
var snapshotAgeDesc = prometheus.NewDesc(
	"funnelbarn_snapshot_age_seconds",
	"Seconds since the in-memory snapshot last loaded from the database, by snapshot.",
	[]string{"snapshot"}, nil,
)

type snapshotAgeCollector struct {
	mu   sync.Mutex
	ages map[string]func() time.Duration
}

func (c *snapshotAgeCollector) Describe(ch chan<- *prometheus.Desc) { ch <- snapshotAgeDesc }

func (c *snapshotAgeCollector) Collect(ch chan<- prometheus.Metric) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for name, age := range c.ages {
		ch <- prometheus.MustNewConstMetric(snapshotAgeDesc, prometheus.GaugeValue, age().Seconds(), name)
	}
}

var snapshotAges = &snapshotAgeCollector{ages: map[string]func() time.Duration{}}

func init() { prometheus.MustRegister(snapshotAges) }

// SetSnapshotAge reports age as the named snapshot's age. A later call for the
// same name replaces the earlier one.
func SetSnapshotAge(name string, age func() time.Duration) {
	snapshotAges.mu.Lock()
	defer snapshotAges.mu.Unlock()
	snapshotAges.ages[name] = age
}
