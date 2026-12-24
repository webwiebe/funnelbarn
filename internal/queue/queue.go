// Package queue implements the durable command transport on a Redis (or
// Valkey) list. Producers LPUSH encoded commands; the single consumer moves
// each one onto a processing list with BLMOVE, applies it, and acks by removing
// it from there. A consumer that dies between receive and ack leaves the item
// in the processing list, and Recover puts it back on the queue.
package queue

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/redis/go-redis/v9/maintnotifications"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/wiebe-xyz/funnelbarn/internal/metrics"
)

const (
	keyPrefix = "funnelbarn:queue:"
	// defaultPollTimeout is how long Receive blocks before reporting an idle queue.
	defaultPollTimeout = 2 * time.Second
	// minIdleConns is how many connections the pool keeps open between bursts.
	minIdleConns = 4

	// A call that is not bounded by its caller waits for a stalled Valkey up to
	// dialTimeout or readTimeout, and go-redis tries it maxRetries more times
	// with a growing pause, so a stall of a few seconds ends in a result and not
	// an error. Callers on a request path bound the call with their own context.
	dialTimeout     = 5 * time.Second
	readTimeout     = 3 * time.Second
	writeTimeout    = 3 * time.Second
	maxRetries      = 3
	minRetryBackoff = 250 * time.Millisecond
	maxRetryBackoff = 2 * time.Second
)

var tracer = otel.Tracer("funnelbarn/queue")

// NewClient builds a Redis client from redisURL without connecting, so startup
// never blocks on Redis. The connection is established on first use.
func NewClient(redisURL string) (*redis.Client, error) {
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		// url.Error quotes the whole URL, password included; keep only the cause.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("queue: parse redis url: %w", err)
	}
	applyPoolOptions(opts)
	return redis.NewClient(opts), nil
}

// applyPoolOptions keeps publishes off the connection-setup path. Every
// evaluate publishes while the request waits, and a burst of concurrent
// evaluates used to open fresh connections: a DNS search-path lookup, TCP,
// HELLO with AUTH, two CLIENT SETINFO and a CLIENT MAINT_NOTIFICATIONS, which
// took 10-75 ms in production. Warm idle connections absorb a burst, and the
// two optional handshakes are dropped because Valkey has no use for them.
func applyPoolOptions(opts *redis.Options) {
	setIfZero(&opts.DialTimeout, dialTimeout)
	setIfZero(&opts.ReadTimeout, readTimeout)
	setIfZero(&opts.WriteTimeout, writeTimeout)
	setIfZero(&opts.MinRetryBackoff, minRetryBackoff)
	setIfZero(&opts.MaxRetryBackoff, maxRetryBackoff)
	if opts.MaxRetries == 0 {
		opts.MaxRetries = maxRetries
	}
	opts.MinIdleConns = minIdleConns
	opts.DisableIdentity = true
	opts.MaintNotificationsConfig = &maintnotifications.Config{Mode: maintnotifications.ModeDisabled}
}

// setIfZero sets *d to def unless the URL already set it.
func setIfZero(d *time.Duration, def time.Duration) {
	if *d == 0 {
		*d = def
	}
}

// observe records the round trip of one call and counts it when it timed out.
func observe(op string, start time.Time, err error) {
	metrics.ValkeyCallSeconds.WithLabelValues(op).Observe(time.Since(start).Seconds())
	countTimeout(op, err)
}

// countTimeout counts err when the call ran out of time.
func countTimeout(op string, err error) {
	if isTimeout(err) {
		metrics.ValkeyTimeouts.WithLabelValues(op).Inc()
	}
}

func isTimeout(err error) bool {
	if err == nil {
		return false
	}
	var ne net.Error
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout())
}

// Ping verifies that Redis is reachable.
func Ping(ctx context.Context, client *redis.Client) error {
	if err := client.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("queue: redis ping: %w", err)
	}
	return nil
}

// Option configures a RedisList.
type Option func(*RedisList)

// WithPollTimeout sets how long Receive blocks waiting for an item. Redis
// blocking commands take whole seconds; go-redis rounds shorter values up to 1s.
func WithPollTimeout(d time.Duration) Option {
	return func(l *RedisList) { l.pollTimeout = d }
}

// RedisList is a reliable FIFO queue on two Redis lists: the queue itself and
// a processing list holding items received but not yet acked.
type RedisList struct {
	client      *redis.Client
	name        string
	queueKey    string
	procKey     string
	pollTimeout time.Duration
}

// NewRedisList returns a queue named name, stored under
// "funnelbarn:queue:<name>" and "funnelbarn:queue:<name>:processing".
func NewRedisList(client *redis.Client, name string, opts ...Option) *RedisList {
	l := &RedisList{
		client:      client,
		name:        name,
		queueKey:    keyPrefix + name,
		procKey:     keyPrefix + name + ":processing",
		pollTimeout: defaultPollTimeout,
	}
	for _, opt := range opts {
		opt(l)
	}
	return l
}

// Publish appends one payload to the queue.
func (l *RedisList) Publish(ctx context.Context, payload []byte) error {
	ctx, span := tracer.Start(ctx, "queue.publish",
		trace.WithAttributes(attribute.String("queue.name", l.name)),
	)
	defer span.End()

	start := time.Now()
	err := l.client.LPush(ctx, l.queueKey, payload).Err()
	observe("publish", start, err)
	if err != nil {
		err = fmt.Errorf("queue: lpush: %w", err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

// PublishBatch appends payloads in order with one LPUSH, so either all of them
// are queued or none is. An empty batch does nothing.
func (l *RedisList) PublishBatch(ctx context.Context, payloads [][]byte) error {
	if len(payloads) == 0 {
		return nil
	}
	ctx, span := tracer.Start(ctx, "queue.publish_batch",
		trace.WithAttributes(
			attribute.String("queue.name", l.name),
			attribute.Int("queue.batch_size", len(payloads)),
		),
	)
	defer span.End()

	args := make([]interface{}, len(payloads))
	for i, p := range payloads {
		args[i] = p
	}
	start := time.Now()
	err := l.client.LPush(ctx, l.queueKey, args...).Err()
	observe("publish_batch", start, err)
	if err != nil {
		err = fmt.Errorf("queue: lpush: %w", err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

// Name returns the name NewRedisList got.
func (l *RedisList) Name() string { return l.name }

// QueuedLen returns the number of payloads waiting to be received, processing
// list excluded. Producers compare it with their length cap.
func (l *RedisList) QueuedLen(ctx context.Context) (int64, error) {
	start := time.Now()
	n, err := l.client.LLen(ctx, l.queueKey).Result()
	observe("len", start, err)
	if err != nil {
		return 0, fmt.Errorf("queue: llen: %w", err)
	}
	return n, nil
}

// Receive blocks for up to the poll timeout and returns the oldest payload,
// moved onto the processing list. The returned ack removes exactly that payload
// from the processing list. An idle queue returns a nil payload and nil error.
func (l *RedisList) Receive(ctx context.Context) ([]byte, func(context.Context) error, error) {
	ctx, span := tracer.Start(ctx, "queue.receive",
		trace.WithAttributes(attribute.String("queue.name", l.name)),
	)
	defer span.End()

	val, err := l.client.BLMove(ctx, l.queueKey, l.procKey, "RIGHT", "LEFT", l.pollTimeout).Result()
	if errors.Is(err, redis.Nil) {
		return nil, nil, nil
	}
	countTimeout("receive", err)
	if err != nil {
		err = fmt.Errorf("queue: blmove: %w", err)
		span.SetStatus(codes.Error, err.Error())
		return nil, nil, err
	}

	ack := func(ctx context.Context) error {
		start := time.Now()
		err := l.client.LRem(ctx, l.procKey, 1, val).Err()
		observe("ack", start, err)
		if err != nil {
			return fmt.Errorf("queue: lrem: %w", err)
		}
		return nil
	}
	return []byte(val), ack, nil
}

// Recover moves everything left in the processing list back onto the queue and
// returns how many items it moved. Items go to the consuming end, so they are
// received next and keep their original order. Receive pushes onto the left of
// the processing list, so the newest item sits at the left: moving left to
// right puts the oldest one last, on the end Receive pops from.
func (l *RedisList) Recover(ctx context.Context) (int, error) {
	moved := 0
	for {
		_, err := l.client.LMove(ctx, l.procKey, l.queueKey, "LEFT", "RIGHT").Result()
		if errors.Is(err, redis.Nil) {
			return moved, nil
		}
		if err != nil {
			return moved, fmt.Errorf("queue: lmove: %w", err)
		}
		moved++
	}
}

// Len returns the number of payloads waiting, processing list included.
func (l *RedisList) Len(ctx context.Context) (int64, error) {
	pipe := l.client.Pipeline()
	queued := pipe.LLen(ctx, l.queueKey)
	processing := pipe.LLen(ctx, l.procKey)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, fmt.Errorf("queue: llen: %w", err)
	}
	return queued.Val() + processing.Val(), nil
}
